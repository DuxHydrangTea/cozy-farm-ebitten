package main

import "testing"

func TestDevDSNRequiresDedicatedLocalDatabase(t *testing.T) {
	cases := []struct {
		dsn, confirm string
		accepted     bool
	}{
		{"postgres://localuser@127.0.0.1:55437/cozyfarm_mmo_dev?sslmode=disable", "cozyfarm_mmo_dev", true},
		{"postgres://localuser@localhost:55437/cozyfarm_mmo_dev?sslmode=disable", "cozyfarm_mmo_dev", true},
		{"postgres://localuser@127.0.0.1:55437/cozyfarm_mmo_dev?sslmode=disable", "wrong", false},
		{"postgres://localuser@127.0.0.1:55437/postgres?sslmode=disable", "postgres", false},
		{"postgres://localuser@203.0.113.7:55437/cozyfarm_mmo_dev?sslmode=disable", "cozyfarm_mmo_dev", false},
		{"host=127.0.0.1,203.0.113.7 port=55437 dbname=cozyfarm_mmo_dev user=localuser sslmode=disable", "cozyfarm_mmo_dev", false},
	}
	for i, c := range cases {
		if (devDSN(c.dsn, c.confirm) == nil) != c.accepted {
			t.Fatalf("case %d", i)
		}
	}
}
