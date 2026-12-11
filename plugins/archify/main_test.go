package main

import (
	"testing"

	"himind-plugin/archify/internal/archify"
	"himind-plugin/archify/internal/himindjsonrpc"
)

func TestUnknownCapabilityIsRejected(t *testing.T) {
	service, err := archify.NewService()
	if err != nil {
		t.Fatal(err)
	}
	_, rpcError := service.Handle(himindjsonrpc.Request{Method: "archify.unknown"})
	if rpcError == nil {
		t.Fatal("expected an unknown-capability error")
	}
}

func TestCatalogListsAllDiagramTypes(t *testing.T) {
	service, err := archify.NewService()
	if err != nil {
		t.Fatal(err)
	}
	result, rpcError := service.Handle(himindjsonrpc.Request{Method: "archify.catalog.list"})
	if rpcError != nil {
		t.Fatal(rpcError)
	}
	catalog, ok := result.(archify.Catalog)
	if !ok {
		t.Fatalf("unexpected catalog result: %#v", result)
	}
	if len(catalog.Types) < 10 {
		t.Fatalf("expected at least 10 types, got %d", len(catalog.Types))
	}
}
