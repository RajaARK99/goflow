module github.com/RajaARK99/goflow/examples

go 1.27.0

require (
	github.com/Oudwins/zog v0.24.0
	github.com/RajaARK99/goflow v0.1.0
	github.com/RajaARK99/goflow/adapters/jwt v0.1.0
	github.com/RajaARK99/goflow/adapters/websocket v0.1.0
	github.com/RajaARK99/goflow/adapters/zog v0.1.0
	github.com/coder/websocket v1.8.17
	github.com/golang-jwt/jwt/v5 v5.4.0
)

require golang.org/x/exp v0.0.0-20240613232115-7f521ea00fb8 // indirect

replace (
	github.com/RajaARK99/goflow => ../
	github.com/RajaARK99/goflow/adapters/jwt => ../adapters/jwt
	github.com/RajaARK99/goflow/adapters/websocket => ../adapters/websocket
	github.com/RajaARK99/goflow/adapters/zog => ../adapters/zog
)
