package gmail

import (
	"encoding/base64"
	"strconv"
	"strings"
	"testing"
)

func TestParseMessage_PrefersPlainTextAndKeepsAllAttachments(t *testing.T) {
	raw := strings.Join([]string{
		"From: =?UTF-8?Q?Mar=C3=ADa?= <maria@example.com>",
		"Subject: =?UTF-8?Q?Cotizaci=C3=B3n?=", "MIME-Version: 1.0",
		`Content-Type: multipart/mixed; boundary="mixed"`, "",
		"--mixed", `Content-Type: multipart/alternative; boundary="alternative"`, "",
		"--alternative", `Content-Type: text/plain; charset="UTF-8"`,
		"Content-Transfer-Encoding: quoted-printable", "", "20 bolsas de cemento",
		"--alternative", `Content-Type: text/html; charset="UTF-8"`, "",
		"<p>20 bolsas de cemento</p>", "--alternative--",
		"--mixed", "Content-Type: application/pdf", `Content-Disposition: attachment; filename="pedido.pdf"`,
		"Content-Transfer-Encoding: base64", "", "cGRmLWRhdGE=",
		"--mixed", "Content-Type: application/octet-stream", `Content-Disposition: attachment; filename="otros.bin"`,
		"Content-Transfer-Encoding: base64", "", "YWJj", "--mixed--", "",
	}, "\r\n")
	message, err := ParseMessage([]byte(raw), 1024, 20)
	if err != nil {
		t.Fatal(err)
	}
	if message.Sender != "maria@example.com" || message.SenderName != "María" ||
		message.Subject != "Cotización" || message.Text != "20 bolsas de cemento" {
		t.Fatalf("parsed message = %+v", message)
	}
	if len(message.Attachments) != 2 || message.Attachments[0].Filename != "pedido.pdf" ||
		message.Attachments[0].ContentType != "application/pdf" ||
		string(message.Attachments[0].Content) != "pdf-data" ||
		message.Attachments[1].Filename != "otros.bin" || string(message.Attachments[1].Content) != "abc" {
		t.Fatalf("attachments = %+v", message.Attachments)
	}
}

func TestParseMessage_ReadsThreadingAndAutomationHeaders(t *testing.T) {
	for _, tc := range []struct {
		name, headers, messageID string
		automated                bool
	}{
		{name: "a person's reply", headers: "Message-ID: <CAB123@mail.gmail.com>", messageID: "<CAB123@mail.gmail.com>"},
		{name: "an out-of-office", headers: "Auto-Submitted: auto-replied", automated: true},
		{name: "an explicit human", headers: "Auto-Submitted: no"},
		{name: "a newsletter", headers: "Precedence: bulk", automated: true},
		{name: "a mailing list", headers: "List-Unsubscribe: <mailto:out@list.test>", automated: true},
		{name: "a malformed id", headers: "Message-ID: <a b@x.test>"},
		{name: "a bounce", headers: "Return-Path: <>", automated: true},
		{name: "an autoreply mark", headers: "X-Autoreply: yes", automated: true},
		{name: "an autorespond mark", headers: "X-Autorespond: Fuera de la oficina", automated: true},
	} {
		raw := strings.Join([]string{"From: cliente@example.com", tc.headers, "Content-Type: text/plain", "", "Juan Pérez", ""}, "\r\n")
		message, err := ParseMessage([]byte(raw), 1024, 20)
		if err != nil {
			t.Fatal(err)
		}
		if message.MessageID != tc.messageID || message.Automated != tc.automated {
			t.Errorf("%s: id %q automated %v", tc.name, message.MessageID, message.Automated)
		}
	}
}

func TestParseMessage_TreatsADeliveryReportAsAutomated(t *testing.T) {
	raw := strings.Join([]string{"From: MAILER-DAEMON@mx.test", `Content-Type: multipart/report; report-type=delivery-status; boundary="r"`, "",
		"--r", "Content-Type: text/plain", "", "Delivery failed", "--r--", ""}, "\r\n")
	message, err := ParseMessage([]byte(raw), 1024, 20)
	if err != nil || !message.Automated {
		t.Fatalf("delivery report: automated %v, %v", message.Automated, err)
	}
}

func TestParseMessage_ReadsHTMLWhenPlainTextIsAbsent(t *testing.T) {
	raw := "From: client@example.com\r\nContent-Type: text/html; charset=utf-8\r\n\r\n" +
		"<html><head><style>secret</style></head><body><p>Necesito &amp; cotizar</p><script>evil()</script></body></html>"
	message, err := ParseMessage([]byte(raw), 1024, 5)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(message.Text, "Necesito & cotizar") ||
		strings.Contains(message.Text, "secret") || strings.Contains(message.Text, "evil") {
		t.Fatalf("HTML body = %q", message.Text)
	}
}

func TestParseMessage_UsesHTMLWhenPlainTextIsEmpty(t *testing.T) {
	raw := "Content-Type: multipart/alternative; boundary=b\r\n\r\n" +
		"--b\r\nContent-Type: text/plain\r\n\r\n\r\n" +
		"--b\r\nContent-Type: text/html\r\n\r\nCemento<br/>10 bolsas\r\n--b--\r\n"
	message, err := ParseMessage([]byte(raw), 1024, 5)
	if err != nil || !strings.Contains(message.Text, "Cemento 10 bolsas") {
		t.Fatalf("HTML fallback = %q, error = %v", message.Text, err)
	}
}

func TestParseMessage_RejectsOversizedPartsAndTooManyParts(t *testing.T) {
	raw := "From: c@example.com\r\nContent-Type: text/plain\r\n\r\n" + strings.Repeat("a", 20)
	if _, err := ParseMessage([]byte(raw), 5, 1); err == nil {
		t.Fatal("oversized part must be refused")
	}
	multiple := "Content-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\nContent-Type: text/plain\r\n\r\na\r\n--b\r\nContent-Type: text/plain\r\n\r\nb\r\n--b--\r\n"
	if _, err := ParseMessage([]byte(multiple), 100, 1); err == nil {
		t.Fatal("too many parts must be refused")
	}
}

func TestDecodeRaw_BoundsAndDecodesGmailBase64URL(t *testing.T) {
	content := []byte("From: client@example.com\r\n\r\n20 bolsas")
	encoded := base64.RawURLEncoding.EncodeToString(content)
	decoded, err := DecodeRaw(encoded, int64(len(content)))
	if err != nil || string(decoded) != string(content) {
		t.Fatalf("decoded = %q, %v", decoded, err)
	}
	if _, err := DecodeRaw(encoded, int64(len(content)-1)); err == nil {
		t.Fatal("oversized raw message must be refused")
	}
	if _, err := DecodeRaw("invalid!", 100); err == nil {
		t.Fatal("invalid base64url must be refused")
	}
}

func TestParseMessage_ListsTheMessagesAReplyAnswers(t *testing.T) {
	raw := strings.Join([]string{
		"From: cliente@example.com",
		"In-Reply-To: <b@mail.test>",
		"References: <a@mail.test>\r\n <b@mail.test> <no-at-sign> <c@mail.test>",
		"Content-Type: text/plain", "", "Dale, mandame 30", "",
	}, "\r\n")
	message, err := ParseMessage([]byte(raw), 1024, 20)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"<b@mail.test>", "<a@mail.test>", "<c@mail.test>"}
	if strings.Join(message.Referenced, " ") != strings.Join(want, " ") {
		t.Errorf("referenced = %q, want %q", message.Referenced, want)
	}

	long := make([]string, 0, maxReferencedMessageIDs+10)
	for i := range maxReferencedMessageIDs + 10 {
		long = append(long, "<m"+strconv.Itoa(i)+"@mail.test>")
	}
	raw = strings.Join([]string{"From: cliente@example.com", "References: " + strings.Join(long, " "), "Content-Type: text/plain", "", "x", ""}, "\r\n")
	if message, err = ParseMessage([]byte(raw), 1024, 20); err != nil {
		t.Fatal(err)
	}
	if len(message.Referenced) != maxReferencedMessageIDs {
		t.Errorf("a long References kept %d ids, want %d", len(message.Referenced), maxReferencedMessageIDs)
	}
}

func TestValidThreadID_AcceptsOnlyGmailHex(t *testing.T) {
	for id, want := range map[string]bool{
		"18c2f0a9b1d3e4f5": true, "": false, "18c2 f0": false, "<a@b>": false,
		strings.Repeat("a", 65): false,
	} {
		if got := validThreadID(id); got != want {
			t.Errorf("validThreadID(%q) = %v, want %v", id, got, want)
		}
	}
}
