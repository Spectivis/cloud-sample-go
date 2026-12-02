package main

import (
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"time"
)

//go:embed page.html
var pageSource string

//go:embed static
var staticFiles embed.FS

var page = template.Must(template.New("guestbook").Parse(pageSource))

const maxPhotoBytes = 2 << 20

// Entry is one guestbook row.
type Entry struct {
	ID        int64
	Name      string
	Message   string
	HasPhoto  bool
	CreatedAt time.Time
}

// pageData is what page.html renders.
type pageData struct {
	Host      string
	Engine    string
	GoVersion string
	Entries   []Entry
	Form      struct{ Name, Message string }
	Errors    []string
}

// app holds the database every handler shares.
type app struct {
	db     *sql.DB
	driver string
}

// routes returns the app's handler.
func (a *app) routes() http.Handler {
	mux := http.NewServeMux()

	// The health check answers without touching the database.
	mux.HandleFunc("GET /up", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "OK")
	})

	static, _ := fs.Sub(staticFiles, "static")
	mux.Handle("GET /starter.css", http.FileServerFS(static))
	mux.Handle("GET /fonts/", http.FileServerFS(static))

	mux.HandleFunc("GET /{$}", a.show)
	mux.HandleFunc("POST /entries", a.store)
	mux.HandleFunc("GET /photos/{id}", a.photo)

	return mux
}

func (a *app) newPage(r *http.Request) (pageData, error) {
	data := pageData{
		Host:      r.Host,
		Engine:    engineName(a.driver),
		GoVersion: strings.Replace(runtime.Version(), "go", "Go ", 1),
	}

	rows, err := a.db.Query(`SELECT id, name, message, photo_type IS NOT NULL, created_at FROM entries ORDER BY id DESC LIMIT 20`)
	if err != nil {
		return data, err
	}
	defer rows.Close()

	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.ID, &e.Name, &e.Message, &e.HasPhoto, &e.CreatedAt); err != nil {
			return data, err
		}
		data.Entries = append(data.Entries, e)
	}
	return data, rows.Err()
}

func (a *app) render(w http.ResponseWriter, status int, data pageData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := page.Execute(w, data); err != nil {
		log.Printf("render: %v", err)
	}
}

func (a *app) show(w http.ResponseWriter, r *http.Request) {
	data, err := a.newPage(r)
	if err != nil {
		log.Printf("page: %v", err)
		http.Error(w, "database error", http.StatusServiceUnavailable)
		return
	}
	a.render(w, http.StatusOK, data)
}

// store saves an entry and its optional photo.
func (a *app) store(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxPhotoBytes+(1<<20))
	if err := r.ParseMultipartForm(1 << 20); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		a.reject(w, r, "", "", "The form was too large or could not be read.")
		return
	}

	name := strings.TrimSpace(r.FormValue("name"))
	message := strings.TrimSpace(r.FormValue("message"))
	if name == "" || message == "" || len(name) > 80 || len(message) > 500 {
		a.reject(w, r, name, message, "Name and message are required.")
		return
	}

	photo, photoType, problem := readPhoto(r)
	if problem != "" {
		a.reject(w, r, name, message, problem)
		return
	}

	query := fmt.Sprintf(`INSERT INTO entries (name, message, photo, photo_type) VALUES (%s, %s, %s, %s)`,
		placeholder(a.driver, 1), placeholder(a.driver, 2), placeholder(a.driver, 3), placeholder(a.driver, 4))
	if _, err := a.db.Exec(query, name, message, photo, photoType); err != nil {
		log.Printf("insert: %v", err)
		http.Error(w, "database error", http.StatusServiceUnavailable)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// reject shows the page again with the form filled in and one error.
func (a *app) reject(w http.ResponseWriter, r *http.Request, name, message, problem string) {
	data, err := a.newPage(r)
	if err != nil {
		http.Error(w, "database error", http.StatusServiceUnavailable)
		return
	}
	data.Form.Name, data.Form.Message = name, message
	data.Errors = []string{problem}
	a.render(w, http.StatusUnprocessableEntity, data)
}

// readPhoto returns the uploaded image and its type, or nils when none was sent.
// The type comes from the file's bytes, not from the browser.
func readPhoto(r *http.Request) (photo []byte, photoType *string, problem string) {
	file, _, err := r.FormFile("photo")
	if err != nil {
		return nil, nil, ""
	}
	defer file.Close()

	photo, err = io.ReadAll(io.LimitReader(file, maxPhotoBytes+1))
	if err != nil || len(photo) == 0 {
		return nil, nil, ""
	}
	if len(photo) > maxPhotoBytes {
		return nil, nil, "The photo must be 2 MB or smaller."
	}
	detected := http.DetectContentType(photo)
	if !strings.HasPrefix(detected, "image/") {
		return nil, nil, "The photo must be an image."
	}
	return photo, &detected, ""
}

func (a *app) photo(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	var photo []byte
	var photoType sql.NullString
	query := fmt.Sprintf(`SELECT photo, photo_type FROM entries WHERE id = %s`, placeholder(a.driver, 1))
	if err := a.db.QueryRow(query, id).Scan(&photo, &photoType); err != nil || !photoType.Valid {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", photoType.String)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Write(photo)
}

func serve() error {
	db, driver, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.Ping(); err != nil {
		return fmt.Errorf("database: %w", err)
	}

	addr := net.JoinHostPort("0.0.0.0", getenv("PORT", "8080"))
	log.Printf("listening on %s", addr)
	return http.ListenAndServe(addr, (&app{db: db, driver: driver}).routes())
}
