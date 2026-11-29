package geoip

import (
	"reflect"
	"testing"
)

func TestLocatable(t *testing.T) {
	for ip, want := range map[string]bool{
		"8.8.8.8": true, "2a01:cb00::1": true,
		"10.0.0.1": false, "192.168.1.2": false, "172.17.0.1": false, "127.0.0.1": false, "::1": false,
		"fe80::1": false, "0.0.0.0": false, "": false, "not-an-ip": false,
	} {
		if got := Locatable(ip); got != want {
			t.Errorf("Locatable(%q) = %v, want %v", ip, got, want)
		}
	}
}

func TestUniq(t *testing.T) {
	if got := uniq([]string{" 1.1.1.1", "1.1.1.1", "", "8.8.8.8"}); !reflect.DeepEqual(got, []string{"1.1.1.1", "8.8.8.8"}) {
		t.Fatalf("got %q", got)
	}
}

func TestNilServiceIsSafe(t *testing.T) {
	var s *Service
	s.Enqueue("8.8.8.8")
	if len(s.Known(t.Context(), []string{"8.8.8.8"})) != 0 || s.Pending() != 0 {
		t.Fatal("nil service knows nothing")
	}
	if info, err := s.Resolve(t.Context(), "8.8.8.8"); info != nil || err != nil {
		t.Fatal("nil service resolves nothing")
	}
}
