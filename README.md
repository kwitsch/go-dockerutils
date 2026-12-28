# go-dockerutils

[![Go Reference](https://pkg.go.dev/badge/github.com/kwitsch/go-dockerutils.svg)](https://pkg.go.dev/github.com/kwitsch/go-dockerutils)
[![CI](https://github.com/kwitsch/go-dockerutils/actions/workflows/ci.yml/badge.svg)](https://github.com/kwitsch/go-dockerutils/actions/workflows/ci.yml)

Small helpers for Go programs that run in a container.

| Package       | Purpose                                                                                 |
| ------------- | --------------------------------------------------------------------------------------- |
| `dockerutils` | starts a process reaper when it is imported                                             |
| `config`      | fills a struct from default values, environment variables and Docker secrets            |
| `net`         | resolves names with a DNS server that is itself found by name, such as a Docker service |

```bash
go get github.com/kwitsch/go-dockerutils
```

It requires Go 1.27.

## Process reaper

```go
import _ "github.com/kwitsch/go-dockerutils"
```

The program of a container runs as process 1. Processes that have lost their parent become its children, and they stay as zombies until process 1 collects their exit status. The import starts a reaper that does this. It needs no call.

- It is active on Linux and only in process 1.
- It collects the exit status of all child processes. `Run` and `Wait` of `os/exec` can therefore fail with `no child processes` in process 1. A program that starts processes and needs their exit status should not import this package; use `docker run --init` instead.
- The import prints two lines to the standard output.

## Configuration

```go
package main

import (
	"fmt"
	"log"
	"time"

	"github.com/kwitsch/go-dockerutils/config"
)

type Settings struct {
	Interval time.Duration  `koanf:"interval" default:"5m"`
	Redis    Redis          `koanf:"redis"`
	Lists    map[int]string `koanf:"lists"`
}

type Redis struct {
	Port     int    `koanf:"port" default:"6379"`
	Password string `koanf:"password"`
}

func main() {
	var settings Settings
	if err := config.Load("APP", &settings); err != nil {
		log.Fatal(err)
	}

	fmt.Println(settings.Redis.Port)
}
```

`Load` applies three layers. A later one replaces an earlier one:

1. the `default` tags, see [creasty/defaults](https://github.com/creasty/defaults)
2. the environment variables that start with the prefix
3. the files in `/run/secrets` that start with the prefix

The name of a variable is the prefix and the path of the `koanf` tags, joined with underscores:

| Variable             | Field            |
| -------------------- | ---------------- |
| `APP_INTERVAL`       | `Interval`       |
| `APP_REDIS_PASSWORD` | `Redis.Password` |
| `APP_LISTS_1`        | `Lists[1]`       |

- The prefix is case-sensitive, the rest of the name is not. The underscore at the end of the prefix is optional in the call of `Load`.
- A tag must not contain an underscore, because every underscore starts the next level.
- An empty variable is a value: a text becomes empty, a number `0` and a boolean `false`. For a duration it is an error.
- A value that does not fit the type of its field is an error. Durations need a unit, for example `90s`.

A secret has the name of the variable it replaces, for example `/run/secrets/APP_REDIS_PASSWORD` or `/run/secrets/APP_redis_password`. White space around its content is removed, and an empty file is ignored. `Load` also sets it as an environment variable of the process, so processes that the program starts inherit it. A secret with the prefix that cannot be read is an error.

## DNS resolver

```go
package main

import (
	"log"
	"time"

	"github.com/kwitsch/go-dockerutils/net"
)

func main() {
	resolver := net.PreResolver{
		Resolver:          "unbound",
		BootstrapResolver: "127.0.0.11",
		Startup:           10 * time.Second,
	}
	if err := resolver.Init(false); err != nil {
		log.Fatal(err)
	}

	client, err := resolver.GetHttpClient()
	if err != nil {
		log.Fatal(err)
	}

	resp, err := client.Get("https://example.com")
	if err != nil {
		log.Fatal(err)
	}
	defer resp.Body.Close()
}
```

| Field               | Variable suffix     | Default of the tag | Description                                                                |
| ------------------- | ------------------- | ------------------ | -------------------------------------------------------------------------- |
| `Resolver`          | `RESOLVER`          |                    | DNS server: IP address or host name, optionally with a port                |
| `BootstrapResolver` | `BOOTSTRAPRESOLVER` | `127.0.0.11:53`    | DNS server that knows the host name of `Resolver`; the default is Docker's |
| `Startup`           | `STARTUP`           | `5s`               | time the host name of `Resolver` has to become resolvable                  |
| `InsecureHttp`      | `INSECUREHTTP`      | `false`            | disables the verification of TLS certificates in the HTTP client           |

The defaults come from `config.Load`. A struct that is filled in code has to set `BootstrapResolver` itself if `Resolver` is a host name.

- `Init` waits until the host name of `Resolver` is known. It tries at least once and returns an error after `Startup`.
- `LookUp`, `GetDialer` and `GetHttpClient` return an error before `Init` was successful.
- The host name of `Resolver` is looked up again for every DNS connection, so the server may change its address.
- The HTTP client has no overall timeout and does not use a proxy.

## Development

```bash
go test ./...
golangci-lint run
```

[AGENTS.md](AGENTS.md) describes the structure and the rules of the repository.

## License

[The Unlicense](LICENSE)
