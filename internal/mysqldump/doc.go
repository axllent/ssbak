/*
Package mysqldump creates MySQL dumps in Go without the 'mysqldump' CLI as a dependency.

# Example

This example uses the mysql driver (https://github.com/go-sql-driver/mysql) to connect to a mysql instance.

	package main

	import (
		"context"
		"database/sql"
	    "fmt"
	    "github.com/axllent/ssbak/internal/mysqldump"
	    "github.com/go-sql-driver/mysql"
	)

	func main() {
	    config := mysql.NewConfig()
	    config.User = "your-user"
	    config.Passwd = "your-pw"
	    config.DBName = "your-db"
	    config.Net = "tcp"
	    config.Addr = "your-hostname:your-port"

	    dumpDir := "dumps"  // you should create this directory
	    dumpFilenameFormat := fmt.Sprintf("%s-20060102T150405", config.DBName)

	    db, err := sql.Open("mysql", config.FormatDSN())
	    if err != nil {
	        fmt.Println("Error opening database: ", err)
	        return
	    }

	    // Register database with mysqldump.
	    dumper, err := mysqldump.Register(db, dumpDir, dumpFilenameFormat, config.DBName)
	    if err != nil {
	        fmt.Println("Error registering database:", err)
	    	return
	    }

	    // Dump database to file.
	    if err = dumper.Dump(context.Background()); err != nil {
	        fmt.Println("Error dumping:", err)
	        return
	    }

	    fmt.Printf("File is saved to %s", dumpFilenameFormat)

	    // Close dumper, connected database and file stream.
	    dumper.Close()
	}
*/
package mysqldump
