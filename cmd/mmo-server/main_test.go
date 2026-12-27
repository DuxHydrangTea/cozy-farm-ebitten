package main

import "testing"

func TestLocalOnlyConfig(t *testing.T) {
	for _, v := range []string{"127.0.0.1:8080", "[::1]:8080"} {
		if !loopbackAddress(v) {
			t.Errorf("reject loopback %s", v)
		}
	}
	for _, v := range []string{"0.0.0.0:8080", "[::]:8080", "localhost:8080", "192.168.1.20:8080", "0.0.0.0", "127.0.0.1:"} {
		if loopbackAddress(v) {
			t.Errorf("accept non-loopback %s", v)
		}
	}
	if !localDevDSN("postgres://qa@127.0.0.1:5432/cozyfarm_mmo_dev?sslmode=disable") {
		t.Fatal("reject local dev DSN")
	}
	for _, v := range []string{"", "postgres://qa@example.com:5432/cozyfarm_mmo_dev", "postgres://qa@127.0.0.1:5432/cozyfarm_production", "host=127.0.0.1,192.168.1.1 dbname=cozyfarm_mmo_dev sslmode=disable", "host=/tmp dbname=cozyfarm_mmo_dev sslmode=disable"} {
		if localDevDSN(v) {
			t.Fatal("accepted non-dev DSN")
		}
	}
}
