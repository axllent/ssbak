//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// server is one database server taking part in the cross-server tests.
type server struct {
	name string
	cfg  dbConfig
}

// loadServers reads TEST_DB_SERVERS, a comma separated list of
// "name=host:port" entries. User, password and database name come from the
// usual TEST_DB_* variables and apply to every server.
func loadServers(t *testing.T) []server {
	t.Helper()

	list := os.Getenv("TEST_DB_SERVERS")
	if list == "" {
		t.Skip("TEST_DB_SERVERS not set; skipping cross-server tests")
	}

	base := dbConfig{
		User: "root",
		Pass: os.Getenv("TEST_DB_PASS"),
		Name: "ssbak_cross",
	}

	if v := os.Getenv("TEST_DB_USER"); v != "" {
		base.User = v
	}

	if v := os.Getenv("TEST_DB_NAME"); v != "" {
		base.Name = v
	}

	var servers []server

	for _, entry := range strings.Split(list, ",") {
		name, addr, ok := strings.Cut(strings.TrimSpace(entry), "=")
		require.True(t, ok, "bad TEST_DB_SERVERS entry %q", entry)

		host, port, ok := strings.Cut(addr, ":")
		require.True(t, ok, "bad address in TEST_DB_SERVERS entry %q", entry)

		cfg := base
		cfg.Host, cfg.Port = host, port
		servers = append(servers, server{name: name, cfg: cfg})
	}

	return servers
}

// TestCrossServer saves a database on every server and restores it on every
// other server, so a snapshot taken on one engine or version can be loaded on
// another. The schema is not compared (column types and collations legitimately
// differ between engines), but table and column names, and every row, must match.
func TestCrossServer(t *testing.T) {
	servers := loadServers(t)

	for _, name := range []string{
		"types_numeric", "types_temporal", "types_text_binary", "types_bit",
		"types_json", "types_spatial", "types_generated", "types_defaults", "objects", "foreign_keys", "foreign_keys_circular", "large",
	} {
		for _, src := range servers {
			for _, dst := range servers {
				if src.name == dst.name {
					continue
				}

				t.Run(fmt.Sprintf("%s/%s to %s", name, src.name, dst.name), func(t *testing.T) {
					// Each subtest uses its own database names on both servers.
					t.Parallel()

					runCross(t, src, dst, name+".sql")
				})
			}
		}
	}
}

// crossFingerprint describes the names and data of a database, independent of
// how each engine spells column types, collations and expressions.
func crossFingerprint(t *testing.T, cfg dbConfig, dbName string) string {
	t.Helper()

	db := cfg.open(t, dbName)

	var b strings.Builder

	b.WriteString("### columns\n")

	for _, r := range queryRows(t, db, fmt.Sprintf(`SELECT table_name, column_name, ordinal_position
		FROM information_schema.columns WHERE table_schema = '%s'
		ORDER BY table_name, ordinal_position`, dbName)) {
		b.WriteString(strings.Join(r, "\t") + "\n")
	}

	fingerprintData(t, db, dbName, &b)

	return b.String()
}

func runCross(t *testing.T, src, dst server, seed string) {
	t.Helper()

	dbName := strings.ToLower(strings.NewReplacer("/", "_", " ", "_", ".", "_", "-", "_").Replace(t.Name()))
	// Keep within MySQL's 64 character limit for database names.
	if len(dbName) > 60 {
		dbName = dbName[len(dbName)-60:]
	}

	srcAdmin, dstAdmin := src.cfg.open(t, ""), dst.cfg.open(t, "")

	drop := func() {
		_, _ = srcAdmin.Exec("DROP DATABASE IF EXISTS `" + dbName + "`")
		_, _ = dstAdmin.Exec("DROP DATABASE IF EXISTS `" + dbName + "`")
	}

	drop()
	t.Cleanup(drop)

	_, err := srcAdmin.Exec("CREATE DATABASE `" + dbName + "` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci")
	require.NoError(t, err)

	b, err := seeds.ReadFile("testdata/" + seed)
	require.NoError(t, err)

	// The default collation of utf8mb4 differs between servers: utf8mb4_0900_ai_ci
	// is not known to older MariaDB, and the utf8mb4_uca1400_ai_ci used by recent
	// MariaDB is not known to MySQL, so a snapshot of a table relying on the
	// default fails to load on the other server (error 1273). Give the tables an
	// explicit collation instead. Silverstripe 6 (checked at 6.3.10) also creates
	// its database with an explicit utf8mb4_unicode_ci default.
	ddl := strings.ReplaceAll(string(b), "DEFAULT CHARSET=utf8mb4", "DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci")

	// MariaDB stores TIME(3) up to 838:59:59.999 but MySQL clamps it to
	// 838:59:59.000 on insert. The dump is correct, it is a server range limit,
	// so keep the extreme value inside the range both accept.
	ddl = strings.ReplaceAll(ddl, "'838:59:59.999'", "'838:59:59.000'")

	// MariaDB writes DEFAULT (UUID()) as DEFAULT uuid() in SHOW CREATE TABLE, which MySQL rejects. That is a
	// difference between the engines, not in the dump, so keep a plain default for the cross-server runs. The
	// expression default itself is covered on each single server.
	ddl = strings.ReplaceAll(ddl, "DEFAULT (UUID())", "DEFAULT NULL")

	_, err = src.cfg.open(t, dbName).Exec(ddl)
	require.NoError(t, err, "seeding %s on %s", seed, src.name)

	before := crossFingerprint(t, src.cfg, dbName)
	require.Greater(t, strings.Count(before, "\n"), 3, "database fingerprint looks empty")

	site := t.TempDir()
	writeEnv(t, site, src.cfg, src.cfg.User, src.cfg.Pass, dbName)

	sspak := filepath.Join(t.TempDir(), "backup.sspak")
	ssbak(t, "save", "--verbose", "--db", site, sspak)

	// Remove the original so the restored copy can only have come from the
	// snapshot, and confirm the destination starts without the database.
	_, err = srcAdmin.Exec("DROP DATABASE `" + dbName + "`")
	require.NoError(t, err)

	require.Empty(t, queryRows(t, dstAdmin, fmt.Sprintf(
		"SELECT schema_name FROM information_schema.schemata WHERE schema_name = '%s'", dbName)),
		"%s must not have the database before the load", dst.name)

	writeEnv(t, site, dst.cfg, dst.cfg.User, dst.cfg.Pass, dbName)
	ssbak(t, "load", "--verbose", "--db", sspak, site)

	after := crossFingerprint(t, dst.cfg, dbName)
	assert.Equal(t, before, after,
		"database restored on %s differs from the original on %s", dst.name, src.name)
}
