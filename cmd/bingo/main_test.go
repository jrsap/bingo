package main

import "testing"

func TestDefaultAddress(t *testing.T) {
	t.Run("loopback by default", func(t *testing.T) {
		t.Setenv("PORT", "")
		if address := defaultAddress(); address != "127.0.0.1:8080" {
			t.Fatalf("unexpected default address %q", address)
		}
	})

	t.Run("platform port", func(t *testing.T) {
		t.Setenv("PORT", "10000")
		if address := defaultAddress(); address != "0.0.0.0:10000" {
			t.Fatalf("unexpected platform address %q", address)
		}
	})
}
