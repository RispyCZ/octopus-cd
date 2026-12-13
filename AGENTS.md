# Project: router-manager

## Stack

- Go 1.27

## Commands

- Run tests: `make test`
- Build: `make build`

## Project structure

- `cmd/api/`         - entry point: environment variables, startup, shutdown
- `internal/config/` - config.yaml parsing and reloading, matching pushes to services
- `internal/server/` - HTTP server and the webhook and redeploy routes
- `internal/deploy/` - deploy queue, container replacement, Docker client

## Don't touch

- `.env` files — never read or modify
- `go.mod` dependency versions — propose changes, don't apply
