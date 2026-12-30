package provider

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// Acceptance: vpsgb_certificate against a test instance (helpers in
// resource_managed_service_acc_test.go).

// accCSR is a real CSR for cn, from a key made and dropped here: the API sees
// the request, never a key.
func accCSR(t *testing.T, cn string) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: cn}}, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der}))
}

func TestAccPaidCertificate(t *testing.T) {
	ref := accRef("cert")
	cn := strings.ToLower(ref) + ".example.com"
	cfg := fmt.Sprintf(`
resource "vpsgb_certificate" "it" {
  product           = "ssl-gb-lite-dv"
  common_name       = %q
  csr               = %q
  validation_method = "dns_cname"
  client_reference  = %q
}
`, cn, accCSR(t, cn), ref)
	addr := "vpsgb_certificate.it"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: accProvider + cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectKnownValue(addr, tfjsonpath.New("price").AtMapKey("due_now"), knownvalue.StringExact("19.99")),
					plancheck.ExpectKnownValue(addr, tfjsonpath.New("price").AtMapKey("recurring"), knownvalue.Null()),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("product"), knownvalue.StringExact("ssl-gb-lite-dv")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("price").AtMapKey("recurring"), knownvalue.Null()),
				},
			},
			{
				// Paid, placed with the CA, validated, collected.
				PreConfig: func() { settleOrderArgs(t, ref, "--approve") },
				Config:    accProvider + cfg + accReady(addr),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("vpsgb_order_ready.it", tfjsonpath.New("status"), knownvalue.StringExact("active")),
				},
			},
			{
				ResourceName: addr, ImportState: true, ImportStateVerify: true,
				// Not read back: the CSR (stored as sent, trimmed) and server_type.
				ImportStateVerifyIgnore: []string{"csr", "server_type", "organization"},
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					return s.RootModule().Resources[addr].Primary.ID, nil
				},
				Config: accProvider + cfg + accReady(addr),
			},
			{
				Config: accProvider + cfg + accReady(addr),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("status"), knownvalue.StringExact("active")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("certificate_pem"), knownvalue.StringRegexp(regexp.MustCompile(`BEGIN CERTIFICATE`))),
				},
			},
			{Config: accProvider, ExpectError: regexp.MustCompile(`cannot be destroyed this way`)},
			{Config: accProvider + accRemoved(addr)},
		},
	})
}
