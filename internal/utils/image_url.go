package utils

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"
)

// Validação de imageUrl de broadcast (URL que o Telegram busca).
//
// Além do formato (https, sem credenciais, porta 443), resolve o
// hostname e recusa se QUALQUER endereço for loopback/privado/
// link-local/reservado: hostname público apontando para IP interno
// (DNS rebinding estático) não passa. Residual conhecido: o
// Telegram resolve o nome de novo ao buscar (TOCTOU) — não há como
// fixar o IP para o fetcher dele; a checagem aqui + a revalidação
// no worker fecham o caso estático e o job legado/replay.

// IPResolver é o subconjunto de net.Resolver usado aqui.
type IPResolver interface {
	LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error)
}

var (
	// ImageURLResolver é injetável em teste.
	ImageURLResolver IPResolver = net.DefaultResolver
	imageURLTimeout             = 3 * time.Second
)

// ErrImageURLInvalid marca URL recusada de forma definitiva
// (formato/host interno); erro de DNS transitório volta como erro
// comum para o chamador decidir retry x recusa.
var ErrImageURLInvalid = fmt.Errorf("imageUrl inválida")

func ValidatePublicHTTPSImageURL(ctx context.Context, raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return fmt.Errorf("%w: deve ser uma URL https válida", ErrImageURLInvalid)
	}
	if port := u.Port(); port != "" && port != "443" {
		return fmt.Errorf("%w: porta não permitida", ErrImageURLInvalid)
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".home.arpa") {
		return fmt.Errorf("%w: host interno", ErrImageURLInvalid)
	}
	if ip := net.ParseIP(host); ip != nil {
		if isNonPublicIP(ip) {
			return fmt.Errorf("%w: IP interno", ErrImageURLInvalid)
		}
		return nil
	}
	lookupCtx, cancel := context.WithTimeout(ctx, imageURLTimeout)
	defer cancel()
	addrs, err := ImageURLResolver.LookupIPAddr(lookupCtx, host)
	if err != nil {
		return fmt.Errorf("resolver imageUrl: %w", err)
	}
	if len(addrs) == 0 {
		return fmt.Errorf("%w: host sem endereços", ErrImageURLInvalid)
	}
	for _, addr := range addrs {
		if isNonPublicIP(addr.IP) {
			return fmt.Errorf("%w: host resolve para IP interno", ErrImageURLInvalid)
		}
	}
	return nil
}

var nonPublicCIDRs = func() []*net.IPNet {
	var nets []*net.IPNet
	for _, cidr := range []string{
		"100.64.0.0/10",   // CGNAT (IsPrivate já cobre, explícito)
		"192.0.0.0/24",    // IETF protocol assignments
		"192.0.2.0/24",    // TEST-NET-1
		"198.51.100.0/24", // TEST-NET-2
		"203.0.113.0/24",  // TEST-NET-3
		"198.18.0.0/15",   // benchmarking
		"240.0.0.0/4",     // reservado
		"255.255.255.255/32",
		"2001:db8::/32", // documentação IPv6
	} {
		if _, n, err := net.ParseCIDR(cidr); err == nil {
			nets = append(nets, n)
		}
	}
	return nets
}()

func isNonPublicIP(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() ||
		ip.IsInterfaceLocalMulticast() {
		return true
	}
	for _, n := range nonPublicCIDRs {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}
