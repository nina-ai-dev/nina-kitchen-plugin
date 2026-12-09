//go:build !wasip1

// nina-kitchen-plugin is a WASM module only (main.go): GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared ./cmd/nina-kitchen.
package main

func main() {
	println("nina-kitchen-plugin is a WASM module for Nina: GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared")
}
