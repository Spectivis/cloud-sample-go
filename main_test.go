package main

import (
	"bytes"
	"encoding/base64"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

// Pixel is a 1x1 PNG.
var pixel, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")

func TestMySQLDSNFromURL(t *testing.T) {
	dsn, err := mysqlDSN("mariadb://spx:p%40ss@10.0.0.5:3307/spx_db")
	if err != nil {
		t.Fatal(err)
	}
	if want := "spx:p@ss@tcp(10.0.0.5:3307)/spx_db?parseTime=true"; dsn != want {
		t.Fatalf("got %q, want %q", dsn, want)
	}
}

func TestPlaceholders(t *testing.T) {
	if placeholder("mysql", 2) != "?" || placeholder("pgx", 2) != "$2" {
		t.Fatal("wrong placeholder")
	}
}

func TestHealthCheckNeedsNoDatabase(t *testing.T) {
	rec := httptest.NewRecorder()
	(&app{}).routes().ServeHTTP(rec, httptest.NewRequest("GET", "/up", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestStylesheetAndFontsAreServed(t *testing.T) {
	for _, path := range []string{"/starter.css", "/fonts/geist.woff2", "/fonts/geist-mono.woff2"} {
		rec := httptest.NewRecorder()
		(&app{}).routes().ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: got %d", path, rec.Code)
		}
	}
}

func TestPageRendersEscapedEntries(t *testing.T) {
	var out strings.Builder
	data := pageData{Host: "example.test", Engine: "PostgreSQL", GoVersion: "Go 1.27", Entries: []Entry{{ID: 1, Name: "<b>Ada</b>", Message: "Hi", HasPhoto: true}}}
	if err := page.Execute(&out, data); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"&lt;b&gt;Ada&lt;/b&gt;", `src="/photos/1"`, "example.test", "1 entry shown"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("page lacks %q", want)
		}
	}
}

func TestReadPhotoRejectsNonImages(t *testing.T) {
	req := multipartRequest(t, nil, "note.txt", []byte("not an image"))
	if err := req.ParseMultipartForm(1 << 20); err != nil {
		t.Fatal(err)
	}
	_, _, problem := readPhoto(req)
	if problem == "" {
		t.Fatal("a text file was accepted")
	}
}

// With DATABASE_URL set, the tests below run against that database.
func testApp(t *testing.T) *app {
	t.Helper()
	if openURL() == "" {
		t.Skip("set DATABASE_URL to run the database tests")
	}
	db, driver, err := openDB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := createSchema(db, driver); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DELETE FROM entries"); err != nil {
		t.Fatal(err)
	}
	return &app{db: db, driver: driver}
}

func openURL() string { return getenv("DATABASE_URL", getenv("DB_DATABASE", "")) }

func TestPostingAddsAnEntry(t *testing.T) {
	a := testApp(t)
	handler := a.routes()

	form := url.Values{"name": {"Ada"}, "message": {"Hello there"}}
	req := httptest.NewRequest("POST", "/entries", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("post: got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Hello there") {
		t.Fatalf("page: %d, entry missing", rec.Code)
	}
}

func TestPostingWithAPhotoServesIt(t *testing.T) {
	a := testApp(t)
	handler := a.routes()

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, multipartRequest(t, map[string]string{"name": "Ada", "message": "Look"}, "pixel.png", pixel))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("post: got %d", rec.Code)
	}

	var id int64
	if err := a.db.QueryRow("SELECT MAX(id) FROM entries").Scan(&id); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/photos/"+strconv.FormatInt(id, 10), nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" || !bytes.Equal(rec.Body.Bytes(), pixel) {
		t.Fatalf("photo: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestPostingWithoutAMessageIsRejected(t *testing.T) {
	a := testApp(t)
	form := url.Values{"name": {"Ada"}}
	req := httptest.NewRequest("POST", "/entries", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	a.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("got %d", rec.Code)
	}
	var n int
	if err := a.db.QueryRow("SELECT COUNT(*) FROM entries").Scan(&n); err != nil || n != 0 {
		t.Fatalf("rows: %d %v", n, err)
	}
}

func multipartRequest(t *testing.T, fields map[string]string, fileName string, file []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for k, v := range fields {
		w.WriteField(k, v)
	}
	part, _ := w.CreateFormFile("photo", fileName)
	part.Write(file)
	w.Close()
	req := httptest.NewRequest("POST", "/entries", &body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	return req
}
