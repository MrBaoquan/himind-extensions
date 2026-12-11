package main

import (
	"log"
	"os"

	"himind-plugin/archify/internal/archify"
	"himind-plugin/archify/internal/himindjsonrpc"
)

func main() {
	logger := log.New(os.Stderr, "[archify] ", log.LstdFlags)
	service, err := archify.NewService()
	if err != nil {
		logger.Printf("startup failed: %v", err)
		os.Exit(1)
	}
	logger.Printf("archify runtime %s, workspace %s", service.Bundle.Manifest.UpstreamVersion, service.WorkspaceRoot)
	if err := himindjsonrpc.Serve(os.Stdin, os.Stdout, service.Handle); err != nil {
		logger.Printf("jsonrpc stopped: %v", err)
		os.Exit(1)
	}
}
