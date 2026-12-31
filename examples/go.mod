module github.com/RajaARK99/goflow/examples

go 1.27.0

require (
	github.com/Oudwins/zog v0.24.0
	github.com/RajaARK99/goflow v0.1.0-rc.1
	github.com/RajaARK99/goflow/adapters/jwt v0.1.0-rc.1
	github.com/RajaARK99/goflow/adapters/otel v0.1.0-rc.1
	github.com/RajaARK99/goflow/adapters/websocket v0.1.0-rc.1
	github.com/RajaARK99/goflow/adapters/zog v0.1.0-rc.1
	github.com/coder/websocket v1.8.17
	github.com/golang-jwt/jwt/v5 v5.4.0
)

require (
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/go-logr/logr v1.4.4 // indirect
	github.com/go-logr/stdr v1.2.2 // indirect
	go.opentelemetry.io/auto/sdk v1.2.2 // indirect
	go.opentelemetry.io/otel v1.48.0 // indirect
	go.opentelemetry.io/otel/log v1.48.0 // indirect
	go.opentelemetry.io/otel/metric v1.48.0 // indirect
	go.opentelemetry.io/otel/trace v1.48.0 // indirect
	golang.org/x/exp v0.0.0-20240613232115-7f521ea00fb8 // indirect
)

replace (
	github.com/RajaARK99/goflow => ../
	github.com/RajaARK99/goflow/adapters/jwt => ../adapters/jwt
	github.com/RajaARK99/goflow/adapters/otel => ../adapters/otel
	github.com/RajaARK99/goflow/adapters/websocket => ../adapters/websocket
	github.com/RajaARK99/goflow/adapters/zog => ../adapters/zog
)
