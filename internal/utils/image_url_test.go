package utils

import (
	"context"
	"errors"
	"net"
	"testing"
)

type fakeResolver struct {
	addrs []net.IPAddr
	err   error
}

func (f fakeResolver) LookupIPAddr(_ context.Context, _ string) ([]net.IPAddr, error) {
	return f.addrs, f.err
}

func TestValidatePublicHTTPSImageURL(t *testing.T) {
	old := ImageURLResolver
	defer func() { ImageURLResolver = old }()
	ctx := context.Background()

	ImageURLResolver = fakeResolver{addrs: []net.IPAddr{{IP: net.ParseIP("93.184.216.34")}}}
	if err := ValidatePublicHTTPSImageURL(ctx, "https://cdn.example.com/foto.jpg"); err != nil {
		t.Fatalf("host público recusado: %v", err)
	}

	// DNS rebinding estático: hostname público -> IP interno.
	ImageURLResolver = fakeResolver{addrs: []net.IPAddr{
		{IP: net.ParseIP("93.184.216.34")},
		{IP: net.ParseIP("169.254.169.254")},
	}}
	if err := ValidatePublicHTTPSImageURL(ctx, "https://cdn.example.com/foto.jpg"); !errors.Is(err, ErrImageURLInvalid) {
		t.Fatalf("rebinding deveria ser inválido, veio %v", err)
	}

	for _, bad := range []string{
		"http://cdn.example.com/foto.jpg",
		"https://user:pass@cdn.example.com/foto.jpg",
		"https://cdn.example.com:8443/foto.jpg",
		"https://localhost/foto.jpg",
		"https://127.0.0.1/foto.jpg",
		"https://[::1]/foto.jpg",
		"https://100.64.1.2/foto.jpg",
	} {
		if err := ValidatePublicHTTPSImageURL(ctx, bad); !errors.Is(err, ErrImageURLInvalid) {
			t.Errorf("%q deveria ser inválida, veio %v", bad, err)
		}
	}

	// Falha de DNS é transitória, não "inválida" definitiva.
	ImageURLResolver = fakeResolver{err: errors.New("servfail")}
	if err := ValidatePublicHTTPSImageURL(ctx, "https://cdn.example.com/foto.jpg"); err == nil || errors.Is(err, ErrImageURLInvalid) {
		t.Fatalf("erro de DNS deveria ser transitório, veio %v", err)
	}
}
