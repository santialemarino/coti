package services

import (
	"os"
	"strings"
	"testing"
)

func TestWhatsAppTemplateBodiesMatchTheSetupGuide(t *testing.T) {
	raw, err := os.ReadFile("../../../../docs/technical/whatsapp-cloud-api.md")
	if err != nil {
		t.Fatal(err)
	}

	guide := strings.ReplaceAll(string(raw), "\r\n", "\n")
	_, section, found := strings.Cut(guide, "### Customer-service window\n")
	if !found {
		t.Fatal("customer-service window section missing")
	}
	blocks := strings.Split(section, "\x60\x60\x60")
	var bodies []string
	for i := 1; i < len(blocks); i += 2 {
		code, ok := strings.CutPrefix(blocks[i], "text\n")
		if !ok {
			continue
		}
		lines := strings.Split(strings.TrimSpace(code), "\n")
		for i := range lines {
			lines[i] = strings.TrimPrefix(lines[i], "  ")
		}
		bodies = append(bodies, strings.Join(lines, "\n"))
	}

	want := []string{whatsAppQuoteTemplateBody, whatsAppFollowupTemplateBody}
	if len(bodies) != len(want) {
		t.Fatalf("template bodies in setup guide = %d, want %d", len(bodies), len(want))
	}
	for i := range want {
		if bodies[i] != want[i] {
			t.Errorf("template %d in setup guide differs from the message body", i+1)
		}
	}
}
