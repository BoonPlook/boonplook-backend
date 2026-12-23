# BoonPlook Backend

Backend API written in Go, organized into controller, service, repository,
model, and DTO layers.

## Run

```sh
go run .
```

The API listens on `:8080`. Check that it is running with:

```sh
curl http://localhost:8080/health
```

The health endpoint responds with `{"status":"ok"}`.