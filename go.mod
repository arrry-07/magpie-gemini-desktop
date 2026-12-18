module github.com/arrry-07/magpie-gemini-desktop

go 1.27.5

// golang.org/x/net is used solely by internal/remote for HTTP/2 bidirectional
// gRPC streaming with ReadIdleTimeout/PingTimeout keepalives on long-lived
// ExecuteRemoteTools streams. internal/proto and internal/auth use stdlib only.
require golang.org/x/net v0.62.0

require golang.org/x/text v0.43.0 // indirect
