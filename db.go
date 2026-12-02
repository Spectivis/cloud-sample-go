package main

import (
	"database/sql"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func getenv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

// openDB connects using DATABASE_URL. A postgres:// URL uses the pgx driver.
// Anything else is a MySQL/MariaDB DSN (user:pass@tcp(host:port)/db?...),
// or a mysql:// or mariadb:// URL converted into one. When DATABASE_URL is
// empty it is built from the DB_* parts.
func openDB() (*sql.DB, string, error) {
	raw := os.Getenv("DATABASE_URL")
	if raw == "" {
		raw = fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?parseTime=true",
			os.Getenv("DB_USERNAME"),
			os.Getenv("DB_PASSWORD"),
			getenv("DB_HOST", "localhost"),
			getenv("DB_PORT", "3306"),
			os.Getenv("DB_DATABASE"),
		)
	}

	if strings.HasPrefix(raw, "postgres://") || strings.HasPrefix(raw, "postgresql://") {
		db, err := sql.Open("pgx", raw)
		return db, "pgx", err
	}

	dsn := raw
	if strings.HasPrefix(raw, "mysql://") || strings.HasPrefix(raw, "mariadb://") {
		var err error
		dsn, err = mysqlDSN(raw)
		if err != nil {
			return nil, "", err
		}
	}

	db, err := sql.Open("mysql", dsn)
	return db, "mysql", err
}

// mysqlDSN converts a mysql:// URL into a go-sql-driver DSN.
func mysqlDSN(raw string) (string, error) {
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	password, _ := parsed.User.Password()
	host := parsed.Hostname()
	if parsed.Port() != "" {
		host = net.JoinHostPort(parsed.Hostname(), parsed.Port())
	}
	query := parsed.Query()
	query.Set("parseTime", "true")
	return fmt.Sprintf("%s:%s@tcp(%s)/%s?%s",
		parsed.User.Username(),
		password,
		host,
		strings.TrimPrefix(parsed.Path, "/"),
		query.Encode(),
	), nil
}

// engineName is the name the page shows for a driver.
func engineName(driver string) string {
	if driver == "pgx" {
		return "PostgreSQL"
	}
	return "MariaDB or MySQL"
}

// placeholder returns the bind placeholder for the driver.
func placeholder(driver string, n int) string {
	if driver == "pgx" {
		return fmt.Sprintf("$%d", n)
	}
	return "?"
}

// migrate creates the entries table. The release command runs it before each deploy.
func migrate() error {
	db, driver, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	return createSchema(db, driver)
}

func createSchema(db *sql.DB, driver string) error {
	ddl := `CREATE TABLE IF NOT EXISTS entries (
			id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
			name VARCHAR(80) NOT NULL,
			message VARCHAR(500) NOT NULL,
			photo MEDIUMBLOB NULL,
			photo_type VARCHAR(100) NULL,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`
	if driver == "pgx" {
		ddl = `CREATE TABLE IF NOT EXISTS entries (
			id BIGSERIAL PRIMARY KEY,
			name VARCHAR(80) NOT NULL,
			message VARCHAR(500) NOT NULL,
			photo BYTEA NULL,
			photo_type VARCHAR(100) NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`
	}
	_, err := db.Exec(ddl)
	return err
}
