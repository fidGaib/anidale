//go:build tools

// Инструменты разработки, которые запускаются через go run и должны оставаться в go.mod.
// buf и плагины protoc-gen-go собирают клиент gRPC сервиса media без установки protoc.
package tools

import (
	_ "github.com/99designs/gqlgen"
	_ "github.com/bufbuild/buf/cmd/buf"
	_ "google.golang.org/grpc/cmd/protoc-gen-go-grpc"
	_ "google.golang.org/protobuf/cmd/protoc-gen-go"
)
