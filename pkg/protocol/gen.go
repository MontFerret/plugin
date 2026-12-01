//go:generate protoc -I . --go_out=paths=source_relative:. --go-grpc_out=paths=source_relative:. protocol.proto
package protocol

// Version is the protocol version negotiated during Handshake.
const Version uint32 = 1
