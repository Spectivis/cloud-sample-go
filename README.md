# Spectivis Cloud sample: Go

A small Go guestbook that shows the parts of an app Spectivis Cloud runs for you.

| Part | How the page shows it |
|---|---|
| Database | Entries are rows in the database, created by the `migrate` subcommand. The app reads `DATABASE_URL` and picks the MySQL/MariaDB or Postgres driver from its form. |
| Release command | `./out migrate` creates the table before each deploy. |
| File uploads | An entry can have a photo of up to 2 MB. It is stored in the database and served at `/photos/<id>`. |
| Health check | `GET /up` returns 200 without touching the database. |

This sample has no queue, scheduler or Reverb. A Go app has no worker or scheduler by default, and Cloud gives it no persistent folder, so photos live in the database instead of on disk. There is no Redis and no Node build step.

The page is plain HTML from `net/http` and `html/template`. It uses the same stylesheet and fonts as the other Spectivis Cloud samples, embedded in the binary.

## Deploy it on Spectivis Cloud

1. In Spectivis Cloud, choose New app, then "Deploy a sample", then Go.
2. Leave the Go preset on. It builds with `go build -ldflags="-w -s" -o out`, starts `./out` and sets the release command to `./out migrate`.
3. Open the app. Add an entry, with or without a photo, and it appears at the top of the list.

The app listens on `0.0.0.0:$PORT`. Cloud sets `PORT` and `DATABASE_URL`.

## Run it locally

You need Go 1.27 and a MySQL, MariaDB or Postgres database.

```
go build -o out .
export PORT=8080
export DATABASE_URL='user:pass@tcp(localhost:3306)/guestbook?parseTime=true'
# or: export DATABASE_URL='postgres://postgres:postgres@localhost:5432/guestbook?sslmode=disable'
./out migrate
./out
```

`DATABASE_URL` is a MySQL DSN for MySQL and MariaDB and a URL for Postgres. When it is a `mysql://` or `mariadb://` URL it is converted to a DSN. When it is empty the DSN is built from `DB_HOST`, `DB_PORT`, `DB_DATABASE`, `DB_USERNAME` and `DB_PASSWORD`.

## Test it

```
go test ./...
```

The health check, the stylesheet and the page template are tested without a database. The tests that post entries and photos run when `DATABASE_URL` points at a database; without it they are skipped. They empty the `entries` table, so use a throwaway database.

## Build check

`railpack plan .` with Railpack 0.43.0 detects the Golang provider, installs Go 1.27 and builds with `go build -ldflags="-w -s" -o out`. The start command is `./out`. The release command is not part of the plan. It is set on the Cloud preset to `./out migrate`.
