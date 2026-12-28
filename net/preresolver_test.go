package net

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kwitsch/go-dockerutils/config"
)

// dnsServer answers A queries with the address of the requested name and NXDOMAIN for unknown names.
type dnsServer struct {
	mu      sync.Mutex
	records map[string]net.IP
}

// startDNS starts a DNS server on a free port of the loopback address and returns it with its address.
func startDNS(t *testing.T) (server *dnsServer, address string) {
	t.Helper()

	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	server = &dnsServer{records: make(map[string]net.IP)}

	var serving sync.WaitGroup

	serving.Go(func() {
		buf := make([]byte, 512)

		for {
			n, client, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}

			_, _ = conn.WriteTo(server.answer(buf[:n]), client)
		}
	})
	t.Cleanup(func() {
		_ = conn.Close()

		serving.Wait()
	})

	return server, conn.LocalAddr().String()
}

func (s *dnsServer) set(name, address string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.records[name] = net.ParseIP(address).To4()
}

func (s *dnsServer) answer(query []byte) []byte {
	const headerSize = 12

	var labels []string

	pos := headerSize
	for query[pos] != 0 {
		length := int(query[pos])
		labels = append(labels, string(query[pos+1:pos+1+length]))
		pos += 1 + length
	}

	recordType := query[pos+2]                     // low byte
	response := append([]byte{}, query[:pos+5]...) // up to the root label, type and class
	response[2], response[3] = 0x81, 0x80          // a response, recursion available
	clear(response[6:headerSize])                  // no records

	s.mu.Lock()
	defer s.mu.Unlock()

	address, known := s.records[strings.Join(labels, ".")]

	switch {
	case !known:
		response[3] |= 3 // NXDOMAIN
	case recordType == 1:
		response[7] = 1 // one answer: the name of the question, A, IN, TTL 0, four bytes
		response = append(response, 0xc0, headerSize, 0, 1, 0, 1, 0, 0, 0, 0, 0, 4)
		response = append(response, address...)
	}

	return response
}

func port(t *testing.T, address string) string {
	t.Helper()

	_, port, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}

	return port
}

func TestLookUp(t *testing.T) {
	t.Parallel()

	target, targetAddress := startDNS(t)
	target.set("example.com", "192.0.2.10")

	bootstrap, bootstrapAddress := startDNS(t)
	bootstrap.set("dns.example.com", "127.0.0.1")

	for name, resolver := range map[string]string{
		"address":   targetAddress,
		"host name": "dns.example.com:" + port(t, targetAddress),
	} {
		r := PreResolver{Resolver: resolver, BootstrapResolver: bootstrapAddress}
		if err := r.Init(false); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}

		got, err := r.LookUp("example.com")
		if err != nil || !slices.Equal(got, []string{"192.0.2.10"}) {
			t.Errorf("%s: got %q, %v", name, got, err)
		}

		if got, err := r.LookUp("unknown.example.com"); err == nil {
			t.Errorf("%s: unknown name gave %q", name, got)
		}
	}
}

func TestLookUpFollowsTheAddressOfTheResolver(t *testing.T) {
	t.Parallel()

	target, targetAddress := startDNS(t)
	target.set("example.com", "192.0.2.10")

	bootstrap, bootstrapAddress := startDNS(t)
	bootstrap.set("dns.example.com", "127.0.0.2") // nothing listens there

	r := PreResolver{Resolver: "dns.example.com:" + port(t, targetAddress), BootstrapResolver: bootstrapAddress}
	if err := r.Init(false); err != nil {
		t.Fatal(err)
	}

	if _, err := r.LookUp("example.com"); err == nil {
		t.Fatal("lookup at the old address gave no error")
	}

	bootstrap.set("dns.example.com", "127.0.0.1")

	if _, err := r.LookUp("example.com"); err != nil {
		t.Error(err)
	}
}

func TestInitAddsTheDefaultPort(t *testing.T) {
	t.Parallel()

	for resolver, want := range map[string]string{
		"9.9.9.9":        "9.9.9.9:53",
		"9.9.9.9:5353":   "9.9.9.9:5353",
		"2620:fe::fe":    "[2620:fe::fe]:53",
		"[2620:fe::fe]":  "[2620:fe::fe]:53",
		"[2620:fe::1]:5": "[2620:fe::1]:5",
	} {
		r := PreResolver{Resolver: resolver, BootstrapResolver: resolver}
		if err := r.Init(false); err != nil {
			t.Errorf("%s: %v", resolver, err)
		}

		if r.Resolver != want || r.BootstrapResolver != want {
			t.Errorf("%s: got %s and %s, want %s", resolver, r.Resolver, r.BootstrapResolver, want)
		}
	}
}

func TestInitWaitsForTheResolver(t *testing.T) {
	t.Parallel()

	bootstrap, bootstrapAddress := startDNS(t)

	r := PreResolver{Resolver: "dns.example.com", BootstrapResolver: bootstrapAddress}
	if err := r.Init(false); err == nil {
		t.Error("unknown resolver gave no error")
	}

	time.AfterFunc(100*time.Millisecond, func() { bootstrap.set("dns.example.com", "192.0.2.1") })

	r.Startup = time.Minute
	if err := r.Init(false); err != nil {
		t.Error(err)
	}
}

func TestBeforeInit(t *testing.T) {
	t.Parallel()

	var r PreResolver

	if _, err := r.LookUp("example.com"); err == nil {
		t.Error("LookUp gave no error")
	}

	if _, err := r.GetDialer(); err == nil {
		t.Error("GetDialer gave no error")
	}

	if _, err := r.GetHttpClient(); err == nil {
		t.Error("GetHttpClient gave no error")
	}
}

func TestClientsUseTheResolver(t *testing.T) {
	t.Parallel()

	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") })

	plain := httptest.NewServer(handler)
	defer plain.Close()

	selfSigned := httptest.NewTLSServer(handler)
	defer selfSigned.Close()

	dns, address := startDNS(t)
	dns.set("web.example.com", "127.0.0.1")

	plainURL := "http://web.example.com:" + port(t, plain.Listener.Addr().String())
	selfSignedURL := "https://web.example.com:" + port(t, selfSigned.Listener.Addr().String())

	for _, test := range []struct {
		url      string
		insecure bool
		wantErr  bool
	}{
		{plainURL, false, false},
		{selfSignedURL, false, true},
		{selfSignedURL, true, false},
	} {
		r := PreResolver{Resolver: address, InsecureHttp: test.insecure}
		if err := r.Init(false); err != nil {
			t.Fatal(err)
		}

		client, err := r.GetHttpClient()
		if err != nil {
			t.Fatal(err)
		}
		defer client.CloseIdleConnections()

		resp, err := client.Get(test.url)
		if err == nil {
			_ = resp.Body.Close()
		}

		if (err != nil) != test.wantErr {
			t.Errorf("%s, insecure %t: got error %v", test.url, test.insecure, err)
		}
	}

	r := PreResolver{Resolver: address}
	if err := r.Init(false); err != nil {
		t.Fatal(err)
	}

	dialer, err := r.GetDialer()
	if err != nil {
		t.Fatal(err)
	}

	conn, err := dialer.DialContext(context.Background(), "tcp", "web.example.com:"+port(t, plain.Listener.Addr().String()))
	if err != nil {
		t.Fatal(err)
	}

	_ = conn.Close()
}

// The tags are what an application gets when it embeds the struct in its configuration.
func TestSettingsFromTheEnvironment(t *testing.T) {
	var got struct {
		DNS PreResolver `koanf:"dns"`
	}

	if err := config.Load("PRERESOLVERTEST", &got); err != nil {
		t.Fatal(err)
	}

	if want := (PreResolver{BootstrapResolver: "127.0.0.11:53", Startup: 5 * time.Second}); got.DNS != want {
		t.Errorf("defaults: got %+v, want %+v", got.DNS, want)
	}

	t.Setenv("PRERESOLVERTEST_DNS_RESOLVER", "unbound")
	t.Setenv("PRERESOLVERTEST_DNS_BOOTSTRAPRESOLVER", "192.0.2.1")
	t.Setenv("PRERESOLVERTEST_DNS_STARTUP", "1m")
	t.Setenv("PRERESOLVERTEST_DNS_INSECUREHTTP", "true")

	if err := config.Load("PRERESOLVERTEST", &got); err != nil {
		t.Fatal(err)
	}

	want := PreResolver{Resolver: "unbound", BootstrapResolver: "192.0.2.1", Startup: time.Minute, InsecureHttp: true}
	if got.DNS != want {
		t.Errorf("got %+v, want %+v", got.DNS, want)
	}
}

func TestVerboseIsUsed(t *testing.T) {
	for _, verbose := range []bool{true, false} {
		reader, writer, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}

		stdout := os.Stdout
		os.Stdout = writer

		r := PreResolver{Resolver: "192.0.2.1"}
		err = r.Init(verbose)

		os.Stdout = stdout
		_ = writer.Close()

		if err != nil {
			t.Fatal(err)
		}

		output, err := io.ReadAll(reader)
		if err != nil {
			t.Fatal(err)
		}

		if got := len(bytes.TrimSpace(output)) > 0; got != verbose {
			t.Errorf("verbose %t: got output %q", verbose, output)
		}
	}
}
