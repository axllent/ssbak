package sspak

import (
	"bufio"
	"compress/gzip"
	"context"
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/axllent/ssbak/internal/app"
	"github.com/axllent/ssbak/internal/mysqldump"
	"github.com/axllent/ssbak/internal/utils"
	"github.com/go-sql-driver/mysql"
	"github.com/klauspost/compress/zstd"
)

// validateDBName checks that the database name does not contain characters
// that could break backtick-quoted SQL identifiers.
func validateDBName(name string) error {
	if name == "" {
		return fmt.Errorf("database name is empty")
	}
	if strings.ContainsAny(name, "`\x00") {
		return fmt.Errorf("database name %q contains invalid characters", name)
	}
	return nil
}

// AddDatabase will dump a database and compress it using either gzip or zstd
func (f *File) AddDatabase() error {
	if err := validateDBName(app.DB.Name); err != nil {
		return err
	}

	config := genMySQLConfig()

	f.DatabaseFile = filepath.Join(f.TempFolder, "database.sql.gz")
	if UseZSTD {
		f.DatabaseFile = filepath.Join(f.TempFolder, "database.sql.zst")
	}

	file, err := os.Create(f.DatabaseFile)
	if err != nil {
		return fmt.Errorf("error creating database backup: %s", err.Error())
	}

	defer func() {
		if err := file.Close(); err != nil {
			fmt.Printf("error closing file: %s\n", err)
		}
	}()

	// Open connection to database
	db, err := sql.Open("mysql", config.FormatDSN())
	if err != nil {
		return fmt.Errorf("error opening database: %s", err.Error())
	}

	defer func() { _ = db.Close() }()

	if msg := unsavedObjectsWarning(context.Background(), db); msg != "" {
		fmt.Fprintln(os.Stderr, msg)
	}

	var compressor io.WriteCloser
	if UseZSTD {
		compressor, err = zstd.NewWriter(file)
		if err != nil {
			return fmt.Errorf("error creating zstd writer: %s", err.Error())
		}
	} else {
		compressor = gzip.NewWriter(file)
	}

	app.Log(fmt.Sprintf("Dumping database to '%s'", f.DatabaseFile))

	dumper := mysqldump.Data{
		Connection:       db,
		Out:              compressor,
		MaxAllowedPacket: 512000, // 512KB
	}

	// Dump database to file
	if err = dumper.Dump(context.Background()); err != nil {
		_ = compressor.Close()
		return fmt.Errorf("error dumping: %s", err.Error())
	}

	// Close dumper first
	if err = dumper.Close(); err != nil {
		_ = compressor.Close()
		return fmt.Errorf("error closing dumper: %s", err.Error())
	}

	// Then close and flush compression writer
	if err = compressor.Close(); err != nil {
		return fmt.Errorf("error closing compressor: %s", err.Error())
	}

	outSize, _ := utils.CalcSize(f.DatabaseFile)
	app.Log(fmt.Sprintf("Wrote %s (%s)", f.DatabaseFile, utils.ByteToHr(outSize)))

	return nil
}

// unsavedObjectsWarning returns a warning when the database has triggers, stored routines or events, which ssbak
// does not include in a snapshot. It returns an empty string when there are none. The check is best effort and
// never stops a save: if the counts cannot be read, no warning is given.
func unsavedObjectsWarning(ctx context.Context, db *sql.DB) string {
	var triggers, routines, events int

	err := db.QueryRowContext(ctx, "SELECT "+
		"(SELECT COUNT(*) FROM information_schema.triggers WHERE trigger_schema = DATABASE()), "+
		"(SELECT COUNT(*) FROM information_schema.routines WHERE routine_schema = DATABASE()), "+
		"(SELECT COUNT(*) FROM information_schema.events WHERE event_schema = DATABASE())",
	).Scan(&triggers, &routines, &events)
	if err != nil {
		app.Log(fmt.Sprintf("could not check for triggers, routines and events: %s", err.Error()))

		return ""
	}

	var found []string

	for _, item := range []struct {
		count            int
		singular, plural string
	}{
		{triggers, "trigger", "triggers"},
		{routines, "stored routine", "stored routines"},
		{events, "event", "events"},
	} {
		switch {
		case item.count == 1:
			found = append(found, "1 "+item.singular)
		case item.count > 1:
			found = append(found, fmt.Sprintf("%d %s", item.count, item.plural))
		}
	}

	if len(found) == 0 {
		return ""
	}

	return fmt.Sprintf("Warning: the database contains %s. ssbak does not include triggers, stored routines or "+
		"events in a snapshot, so they will not be restored.", strings.Join(found, ", "))
}

// AddDatabaseFromFile compresses an existing SQL file into the temp folder using
// either gzip or zstd (controlled by UseZSTD), and sets f.DatabaseFile.
func (f *File) AddDatabaseFromFile(sqlFile string) error {
	f.DatabaseFile = filepath.Join(f.TempFolder, "database.sql.gz")
	if UseZSTD {
		f.DatabaseFile = filepath.Join(f.TempFolder, "database.sql.zst")
	}

	src, err := os.Open(filepath.Clean(sqlFile))
	if err != nil {
		return err
	}
	defer func() {
		if err := src.Close(); err != nil {
			fmt.Printf("error closing file: %s\n", err)
		}
	}()

	outFile, err := os.Create(f.DatabaseFile)
	if err != nil {
		return err
	}

	inSize, _ := utils.CalcSize(sqlFile)
	app.Log(fmt.Sprintf("Compressing '%s' (%s) to '%s'", sqlFile, utils.ByteToHr(inSize), f.DatabaseFile))

	var compressor io.WriteCloser
	if UseZSTD {
		compressor, err = zstd.NewWriter(outFile)
		if err != nil {
			_ = outFile.Close()
			return fmt.Errorf("error creating zstd writer: %s", err.Error())
		}
	} else {
		compressor = gzip.NewWriter(outFile)
	}

	if _, err := io.Copy(compressor, src); err != nil {
		_ = compressor.Close()
		_ = outFile.Close()
		return err
	}

	if err := compressor.Close(); err != nil {
		_ = outFile.Close()
		return err
	}

	outSize, _ := utils.CalcSize(f.DatabaseFile)
	app.Log(fmt.Sprintf("Wrote '%s' (%s)", f.DatabaseFile, utils.ByteToHr(outSize)))

	return outFile.Close()
}

// LoadDatabase creates the target database (optionally dropping it first) and
// imports the SQL dump from f.DatabaseFile, supporting both gzip and zstd.
func (f *File) LoadDatabase(dropDatabase bool) error {
	if err := validateDBName(app.DB.Name); err != nil {
		return err
	}

	config := genMySQLConfig()
	configNoDB := *config
	configNoDB.DBName = ""

	adminDB, err := sql.Open("mysql", configNoDB.FormatDSN())
	if err != nil {
		return fmt.Errorf("error opening database connection: %s", err.Error())
	}
	defer func() { _ = adminDB.Close() }()

	if dropDatabase {
		app.Log(fmt.Sprintf("Dropping database '%s'", app.DB.Name))
		if _, err := adminDB.Exec("DROP DATABASE IF EXISTS `" + app.DB.Name + "`"); err != nil {
			return err
		}
		app.Log(fmt.Sprintf("Creating database '%s'", app.DB.Name))
	} else {
		app.Log(fmt.Sprintf("Creating database (if not exists) '%s'", app.DB.Name))
	}

	if _, err := adminDB.Exec("CREATE DATABASE IF NOT EXISTS `" + app.DB.Name + "`"); err != nil {
		return err
	}

	// Import the dump — either stream directly from the sspak or open the temp file.
	var rawReader io.Reader
	if f.SourceSSPak != "" {
		entryReader, cleanup, err := openSSPakEntry(f.SourceSSPak, f.DatabaseFile)
		if err != nil {
			return err
		}
		defer cleanup()
		rawReader = entryReader
	} else {
		file, err := os.Open(filepath.Clean(f.DatabaseFile))
		if err != nil {
			return err
		}
		defer func() {
			if err := file.Close(); err != nil {
				fmt.Printf("error closing file: %s\n", err)
			}
		}()
		rawReader = file
	}

	var reader io.ReadCloser
	if strings.HasSuffix(f.DatabaseFile, ".zst") {
		zstdDecoder, err := zstd.NewReader(rawReader)
		if err != nil {
			return fmt.Errorf("error creating zstd reader: %s", err.Error())
		}
		reader = zstdDecoder.IOReadCloser()
	} else {
		reader, err = gzip.NewReader(rawReader)
		if err != nil {
			return fmt.Errorf("error creating gzip reader: %s", err.Error())
		}
	}
	defer func() { _ = reader.Close() }()

	db, err := sql.Open("mysql", config.FormatDSN())
	if err != nil {
		return fmt.Errorf("error opening database: %s", err.Error())
	}
	defer func() { _ = db.Close() }()

	// Run the whole import on a single connection, as session settings (such as
	// the foreign key checks below) only apply to the connection that set them.
	ctx := context.Background()

	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("error connecting to database: %s", err.Error())
	}
	defer func() { _ = conn.Close() }()

	scanner := bufio.NewScanner(reader)
	scanner.Split(bufio.ScanLines)
	buf := make([]byte, 0, bufio.MaxScanTokenSize)
	// ~32MB buffer to handle very long lines
	scanner.Buffer(buf, bufio.MaxScanTokenSize*500)

	app.Log(fmt.Sprintf("Importing database to '%s'", app.DB.Name))

	// Ensure compatibility with MySQL & MariaDB across strict mode variants
	if _, err := conn.ExecContext(ctx, "SET sql_mode = '';"); err != nil {
		return err
	}

	// Tables are created in alphabetical order, and rows may reference rows that
	// are inserted later, so constraints cannot be checked until the end. The
	// dump header sets these too, but header lines are skipped below.
	if _, err := conn.ExecContext(ctx, "SET foreign_key_checks = 0, unique_checks = 0;"); err != nil {
		return err
	}

	stmt := ""
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case strings.HasPrefix(line, "/*!") || strings.HasPrefix(line, "--") || line == "":
			// skip comments and blank lines
		case strings.HasSuffix(line, ";"):
			stmt += line + " "
			if strings.TrimSpace(stmt) != "" {
				if _, err := conn.ExecContext(ctx, stmt); err != nil {
					return sqlExecError(err, stmt)
				}
			}
			stmt = ""
		default:
			stmt += "\n" + line
		}
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("error reading database dump: %w", err)
	}

	if strings.TrimSpace(stmt) != "" {
		if _, err := conn.ExecContext(ctx, stmt); err != nil {
			return sqlExecError(err, stmt)
		}
	}

	app.Log(fmt.Sprintf("Imported '%s' to '%s'", f.DatabaseFile, app.DB.Name))

	return nil
}

// sqlExecError wraps a SQL execution error with a truncated preview of the
// failing statement to aid debugging.
func sqlExecError(err error, stmt string) error {
	preview := strings.TrimSpace(stmt)
	if len(preview) > 200 {
		preview = preview[:200] + "..."
	}

	return fmt.Errorf("error executing SQL: %w\nstatement: %s", err, preview)
}

func genMySQLConfig() *mysql.Config {
	addr := app.DB.Host
	if app.DB.Port != "" {
		addr += ":" + app.DB.Port
	}

	// Open connection to database
	config := mysql.NewConfig()
	config.User = app.DB.Username
	config.Passwd = app.DB.Password
	config.DBName = app.DB.Name
	config.Net = "tcp"
	config.Addr = addr

	return config
}
