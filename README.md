# Spectivis Cloud sample: Go

A small Go guestbook that shows the parts of an app Spectivis Cloud runs for you.

| Part | How the page shows it |
|---|---|
| Database | Entries are rows in the database, created by the `migrate` subcommand. The app reads `DATABASE_URL` and picks the MySQL/MariaDB or Postgres driver from its form. |
| Health check | `GET /up` returns 200 without touching the database. |

There is no Redis and no build step. The page is plain HTML from `net/http` with one small CSS block.

## Deploy it on Spectivis Cloud

1. In Spectivis Cloud, choose New app, then "Deploy a sample", then Go.
2. Leave the Go preset on. It sets the release command to `./out migrate`.
3. Open the app. Add an entry and it appears at the top of the list.

## Run it locally

You need Go 1.27 and a MySQL or Postgres database.

```
go build -o out .
export PORT=8080
export DATABASE_URL='user:pass@tcp(localhost:3306)/guestbook?parseTime=true'
# or: export DATABASE_URL='postgres://postgres:postgres@localhost:5432/guestbook?sslmode=disable'
./out migrate
./out
```

`DATABASE_URL` is a MySQL DSN for MySQL/MariaDB and a URL for Postgres. When it is a `mysql://` URL it is converted to a DSN. When it is empty the DSN is built from `DB_HOST`, `DB_PORT`, `DB_DATABASE`, `DB_USERNAME` and `DB_PASSWORD`.

## Build check

`railpack plan .` with Railpack 0.43.0 detects the Golang provider and builds with `go build -o out`. The start command is `./out` and the release command is `./out migrate`.
