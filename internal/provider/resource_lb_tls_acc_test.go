// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 evroc

package provider

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"os"
	"testing"
	"text/template"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	lbTLSHostname        = "exact.tls.example.test"
	lbTLSMovedHostname   = "moved.tls.example.test"
	lbTLSWildcardName    = "any.wild.tls.example.test"
	lbTLSWildcardParent  = "wild.tls.example.test"
	lbTLSUnknownHostname = "unknown.example.test"
	lbTLSAddress         = "evroc_loadbalancer.test"
	lbTLSExactAddress    = "evroc_lb_tls_route.exact"
	lbTLSWildcardAddress = "evroc_lb_tls_route.wildcard"
)

//go:embed testdata/lb_tls/main.tf.tmpl
var lbTLSTerraformTemplate string

//go:embed testdata/lb_tls/cloud-init.yaml.tmpl
var lbTLSCloudInitTemplate string

// TestAccEvrocLBTLS_PassthroughBySNI puts two backends behind one address and
// one TLS listener. Each backend terminates TLS itself with its own
// certificate, so the certificate a client receives identifies the backend
// that the load balancer chose from the server name.
func TestAccEvrocLBTLS_PassthroughBySNI(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("set TF_ACC to run the live load balancer workflow")
	}

	name := fmt.Sprintf("tf-test-tls-%d", time.Now().UnixNano())
	exact := newLBL7Certificate(t, nil, 1)
	wildcard := newLBL7Certificate(t, nil, 2)
	initialConfig := lbTLSConfiguration(t, name, exact, wildcard, lbTLSHostname, "initial")
	movedConfig := lbTLSConfiguration(t, name, exact, wildcard, lbTLSMovedHostname, "moved")
	identities := make(map[string]string)
	check := func(hostname, label string) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			checkLBTLSState(hostname, label),
			checkLBTLSIdentities(identities),
			checkLBTLSTraffic(t, lbTLSProbes(hostname, exact.leaf, wildcard.leaf)),
		)
	}

	resource.Test(t, resource.TestCase{
		PreventPostDestroyRefresh: true,
		PreCheck:                  func() { testAccPreCheck(t) }, ProviderFactories: testAccProviderFactories,
		CheckDestroy: checkLBL7Destroy,
		Steps: []resource.TestStep{
			// Each server name must reach its own backend, still encrypted.
			{Config: initialConfig, Check: check(lbTLSHostname, "initial")},
			{ResourceName: lbTLSExactAddress, ImportState: true, ImportStateVerify: true},
			{ResourceName: lbTLSWildcardAddress, ImportState: true, ImportStateVerify: true},
			{ResourceName: lbTLSAddress, ImportState: true, ImportStateVerify: true},
			// Reapplying the same inputs must preserve an empty plan and live traffic.
			{Config: initialConfig, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}, Check: check(lbTLSHostname, "initial")},
			// Changing a route's hostname in place must move live traffic to the new
			// name and stop serving the old one, without touching the other route.
			{Config: movedConfig, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction(lbTLSExactAddress, plancheck.ResourceActionUpdate),
				plancheck.ExpectResourceAction(lbTLSWildcardAddress, plancheck.ResourceActionNoop),
				plancheck.ExpectResourceAction(lbTLSAddress, plancheck.ResourceActionNoop),
			}}, Check: check(lbTLSMovedHostname, "moved")},
		},
	})
}

func lbTLSConfiguration(t *testing.T, name string, exact, wildcard lbL7Certificate, hostname, label string) string {
	t.Helper()
	encoded := func(path string) string {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return base64.StdEncoding.EncodeToString(content)
	}
	render := func(text string, data interface{}) string {
		parsed, err := template.New("tls").Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := parsed.Execute(&out, data); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	cloudInit := render(lbTLSCloudInitTemplate, struct{ ExactCertificate, ExactKey, WildcardCertificate, WildcardKey string }{
		encoded(exact.certificateFile), encoded(exact.privateKeyFile), encoded(wildcard.certificateFile), encoded(wildcard.privateKeyFile),
	})
	return render(lbTLSTerraformTemplate, struct{ Name, CloudInit, Hostname, Label string }{name, cloudInit, hostname, label})
}

func checkLBTLSState(hostname, label string) resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttr(lbTLSExactAddress, "hostnames.#", "1"),
		resource.TestCheckTypeSetElemAttr(lbTLSExactAddress, "hostnames.*", hostname),
		resource.TestCheckResourceAttr(lbTLSExactAddress, "user_labels.purpose", label),
		resource.TestCheckResourceAttrPair(lbTLSExactAddress, "backend_service_ref", "evroc_lb_backend_service.exact", "fqid"),
		resource.TestCheckTypeSetElemAttr(lbTLSWildcardAddress, "hostnames.*", "*.wild.tls.example.test"),
		resource.TestCheckResourceAttrPair(lbTLSExactAddress, "fqid", "data.evroc_lb_tls_route.exact", "fqid"),
		resource.TestCheckTypeSetElemAttr("data.evroc_lb_tls_route.exact", "hostnames.*", hostname),
		resource.TestCheckResourceAttrPair(lbTLSExactAddress, "backend_service_ref", "data.evroc_lb_tls_route.exact", "backend_service_ref"),
		resource.TestCheckResourceAttr("data.evroc_lb_tls_route.exact", "user_labels.purpose", label),
		resource.TestCheckResourceAttrPair(lbTLSAddress, "public_ipv4_address", "data.evroc_loadbalancer.test", "public_ipv4_address"),
		resource.TestCheckResourceAttr(lbTLSAddress, "listener.#", "1"),
		resource.TestCheckTypeSetElemNestedAttrs(lbTLSAddress, "listener.*", map[string]string{"name": "tls", "protocol": "TLS", "port": "443", "route_refs.#": "2", "tls.#": "0"}),
	)
}

// checkLBTLSIdentities verifies the listener references both routes and that
// no step replaced a route or the load balancer.
func checkLBTLSIdentities(identities map[string]string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for address, attribute := range map[string]string{lbTLSAddress: "lb_id", lbTLSExactAddress: "route_id", lbTLSWildcardAddress: "route_id"} {
			state, ok := s.RootModule().Resources[address]
			if !ok {
				return fmt.Errorf("resource %s is missing", address)
			}
			value := state.Primary.Attributes[attribute]
			if value == "" {
				return fmt.Errorf("resource %s has no UUID", address)
			}
			if previous, ok := identities[address]; ok && previous != value {
				return fmt.Errorf("resource %s was replaced", address)
			}
			identities[address] = value
		}
		return resource.ComposeTestCheckFunc(
			resource.TestCheckTypeSetElemAttr(lbTLSAddress, "listener.*.route_refs.*", s.RootModule().Resources[lbTLSExactAddress].Primary.Attributes["fqid"]),
			resource.TestCheckTypeSetElemAttr(lbTLSAddress, "listener.*.route_refs.*", s.RootModule().Resources[lbTLSWildcardAddress].Primary.Attributes["fqid"]),
		)(s)
	}
}

// lbTLSProbe is one TLS handshake through the load balancer. A nil leaf means
// the load balancer must refuse the server name.
type lbTLSProbe struct {
	name, serverName string
	leaf             *x509.Certificate
}

func lbTLSProbes(hostname string, exact, wildcard *x509.Certificate) []lbTLSProbe {
	other := lbTLSMovedHostname
	if hostname == lbTLSMovedHostname {
		other = lbTLSHostname
	}
	return []lbTLSProbe{
		{"exact hostname", hostname, exact},
		{"wildcard hostname", lbTLSWildcardName, wildcard},
		{"hostname the exact route does not list", other, nil},
		{"wildcard does not match its parent", lbTLSWildcardParent, nil},
		{"unknown hostname", lbTLSUnknownHostname, nil},
		{"no server name", "", nil},
	}
}

func checkLBTLSTraffic(t *testing.T, probes []lbTLSProbe) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		ip := s.RootModule().Resources[lbTLSAddress].Primary.Attributes["public_ipv4_address"]
		if net.ParseIP(ip) == nil {
			return fmt.Errorf("load balancer has no public IP")
		}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
		defer cancel()
		return waitLBTLSTraffic(ctx, net.JoinHostPort(ip, "443"), probes)
	}
}

func waitLBTLSTraffic(ctx context.Context, address string, probes []lbTLSProbe) error {
	var last error
	consecutive := 0
	for {
		last = probeLBTLSTraffic(ctx, address, probes)
		if last == nil {
			consecutive++
			if consecutive == 2 {
				return nil
			}
		} else {
			consecutive = 0
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("load balancer traffic did not converge: %w", errors.Join(ctx.Err(), last))
		case <-time.After(2 * time.Second):
		}
	}
}

func probeLBTLSTraffic(ctx context.Context, address string, probes []lbTLSProbe) error {
	for _, probe := range probes {
		// The backends use self-signed certificates, so trust is established by
		// comparing the served leaf, not by chain verification.
		dialer := &tls.Dialer{NetDialer: &net.Dialer{Timeout: 10 * time.Second}, Config: &tls.Config{ServerName: probe.serverName, InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}}
		connection, err := dialer.DialContext(ctx, "tcp", address)
		if probe.leaf == nil {
			if err == nil {
				connection.Close()
				return fmt.Errorf("%s: server name %q reached a backend", probe.name, probe.serverName)
			}
			continue
		}
		if err != nil {
			return fmt.Errorf("%s: %w", probe.name, err)
		}
		served := connection.(*tls.Conn).ConnectionState().PeerCertificates
		connection.Close()
		if len(served) == 0 || !bytes.Equal(served[0].Raw, probe.leaf.Raw) {
			return fmt.Errorf("%s: server name %q reached the wrong backend", probe.name, probe.serverName)
		}
	}
	return nil
}

func TestLBTLSProbeDistinguishesBackends(t *testing.T) {
	exact := newLBL7Certificate(t, nil, 1)
	wildcard := newLBL7Certificate(t, nil, 2)
	pair, err := tls.LoadX509KeyPair(exact.certificateFile, exact.privateKeyFile)
	if err != nil {
		t.Fatal(err)
	}
	// Like the load balancer, the listener only completes handshakes for the
	// server name it routes.
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
		if hello.ServerName != lbTLSHostname {
			return nil, fmt.Errorf("no route for %q", hello.ServerName)
		}
		return &pair, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				connection.(*tls.Conn).HandshakeContext(context.Background())
				connection.Close()
			}()
		}
	}()

	for _, scenario := range []struct {
		name      string
		probe     lbTLSProbe
		wantError bool
	}{
		{"routed name and its backend", lbTLSProbe{"exact", lbTLSHostname, exact.leaf}, false},
		{"routed name reaching another backend", lbTLSProbe{"exact", lbTLSHostname, wildcard.leaf}, true},
		{"refused name", lbTLSProbe{"unknown", lbTLSUnknownHostname, nil}, false},
		{"name expected to be refused but served", lbTLSProbe{"exact", lbTLSHostname, nil}, true},
		{"name expected to be served but refused", lbTLSProbe{"unknown", lbTLSUnknownHostname, exact.leaf}, true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			err := probeLBTLSTraffic(t.Context(), listener.Addr().String(), []lbTLSProbe{scenario.probe})
			if (err != nil) != scenario.wantError {
				t.Fatalf("probe error = %v, want error %v", err, scenario.wantError)
			}
		})
	}
}
