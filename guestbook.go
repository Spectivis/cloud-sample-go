package main

import (
	"database/sql"
	"fmt"
	"html/template"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
)

// Entry is one guestbook row.
type Entry struct {
	ID        int64
	Name      string
	Message   string
	CreatedAt time.Time
}

func getenv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

// openDB connects using DATABASE_URL. A postgres:// URL uses the pgx driver.
// Anything else is a MySQL/MariaDB DSN (user:pass@tcp(host:port)/db?...),
// or a mysql:// URL converted into one. When DATABASE_URL is empty it is
// built from the DB_* parts.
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

// placeholder returns the bind placeholder for the driver.
func placeholder(driver string, n int) string {
	if driver == "pgx" {
		return fmt.Sprintf("$%d", n)
	}
	return "?"
}

func migrate() error {
	db, driver, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()

	var ddl string
	if driver == "pgx" {
		ddl = `CREATE TABLE IF NOT EXISTS entries (
			id BIGSERIAL PRIMARY KEY,
			name VARCHAR(80) NOT NULL,
			message VARCHAR(500) NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`
	} else {
		ddl = `CREATE TABLE IF NOT EXISTS entries (
			id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
			name VARCHAR(80) NOT NULL,
			message VARCHAR(500) NOT NULL,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`
	}

	_, err = db.Exec(ddl)
	return err
}

var page = template.Must(template.New("guestbook").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Spectivis Cloud sample: Go</title>
<style>
body{font-family:system-ui,sans-serif;max-width:40rem;margin:2rem auto;padding:0 1rem;color:#1a1a19}
form{display:grid;gap:.5rem;margin:1rem 0}
input,textarea{font:inherit;padding:.4rem;border:1px solid #ccc;border-radius:.3rem}
button{font:inherit;padding:.4rem 1rem;cursor:pointer}
ul{list-style:none;padding:0}
li{border-top:1px solid #e7e6e2;padding:.6rem 0}
small{color:#6b6b66}
</style>
</head>
<body>
<h1>Guestbook</h1>
<p>A small Go guestbook on Spectivis Cloud. Entries are rows in the database.</p>
<form method="post" action="/entries">
<input name="name" required maxlength="80" placeholder="Your name">
<textarea name="message" required maxlength="500" placeholder="Your message"></textarea>
<button type="submit">Add entry</button>
</form>
{{if .}}<ul>{{range .}}<li><strong>{{.Name}}</strong> <small>{{.CreatedAt.Format "Jan 2, 15:04"}} UTC</small><br>{{.Message}}</li>{{end}}</ul>{{else}}<p>No entries yet.</p>{{end}}
</body>
</html>`))

func serve() error {
	db, driver, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.Ping(); err != nil {
		return fmt.Errorf("database: %w", err)
	}

	mux := http.NewServeMux()

	// The health check answers without touching the database.
	mux.HandleFunc("GET /up", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprintln(w, "OK")
	})

	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		rows, err := db.Query(`SELECT id, name, message, created_at FROM entries ORDER BY id DESC LIMIT 20`)
		if err != nil {
			http.Error(w, "database error", http.StatusServiceUnavailable)
			return
		}
		defer rows.Close()

		var entries []Entry
		for rows.Next() {
			var e Entry
			if err := rows.Scan(&e.ID, &e.Name, &e.Message, &e.CreatedAt); err != nil {
				http.Error(w, "database error", http.StatusServiceUnavailable)
				return
			}
			entries = append(entries, e)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := page.Execute(w, entries); err != nil {
			log.Printf("render: %v", err)
		}
	})

	mux.HandleFunc("POST /entries", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		name := strings.TrimSpace(r.FormValue("name"))
		message := strings.TrimSpace(r.FormValue("message"))
		if name == "" || message == "" || len(name) > 80 || len(message) > 500 {
			http.Error(w, "name and message are required", http.StatusUnprocessableEntity)
			return
		}
		query := fmt.Sprintf(`INSERT INTO entries (name, message) VALUES (%s, %s)`,
			placeholder(driver, 1), placeholder(driver, 2))
		if _, err := db.Exec(query, name, message); err != nil {
			http.Error(w, "database error", http.StatusServiceUnavailable)
			return
		}
		http.Redirect(w, r, "/", http.StatusSeeOther)
	})

	port := getenv("PORT", "8080")
	addr := net.JoinHostPort("0.0.0.0", port)
	log.Printf("listening on %s", addr)
	return http.ListenAndServe(addr, mux)
}
