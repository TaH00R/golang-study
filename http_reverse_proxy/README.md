
# http reverse proxy

a simple http reverse proxy built with go.

it forwards incoming requests to backend servers and uses round-robin load balancing to distribute traffic between them.

## features

- http request forwarding
- path-based routing
- round-robin load balancing
- backend health checks
- automatic unhealthy backend skipping
- request timeouts and error handling
- graceful shutdown

## run

start a few backend servers:

```bash
go run ./cmd/backend 8082
go run ./cmd/backend 8083
go run ./cmd/backend 8084
```

start the proxy:

```bash
go run ./cmd/proxy
```

the proxy runs on `localhost:8080`.

## test

```bash
curl http://localhost:8080/users/profile
```
