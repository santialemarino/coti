//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

func TestWhatsAppProfileName_PreservesTheProviderName(t *testing.T) {
	e := newEnv(t)
	box := e.nameReplyInbox(t, "WhatsApp profile name", false)
	phone := "+5491155550188"
	name := "Obra (5491155550188)"
	message := whatsAppReply(box.channel, uuid.NewString(), strings.TrimPrefix(phone, "+"), "10 bolsas de cemento")
	message.SenderLabel = &name
	if err := box.service.Ingest(context.Background(), []domain.InboundTextMessage{message}); err != nil {
		t.Fatal(err)
	}
	if got := e.contactName(t, box.account, phone); got != name {
		t.Fatalf("profile name = %q, want provider name %q", got, name)
	}
	var label string
	if err := e.db.CrossAccount().QueryRow(context.Background(), `SELECT sender_label FROM inbound_channel_message WHERE account_id=$1`, box.account).Scan(&label); err != nil {
		t.Fatal(err)
	}
	if label != name {
		t.Fatalf("stored sender label = %q, want %q", label, name)
	}
}

func TestWhatsAppProfileName_MigrationRepairsOnlyContactMatchedLabels(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	account, branch := e.seedAccount(t, "WhatsApp label migration")
	otherAccount, _ := e.seedAccount(t, "Foreign WhatsApp labels")
	tx, err := e.db.AdminTx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	survivor := uuid.New()
	exec(`INSERT INTO client(id,account_id,name) VALUES($1,$2,'Survivor')`, survivor, account)
	channels := map[string]uuid.UUID{}
	for _, kind := range []string{"WHATSAPP", "EMAIL", "MANUAL_ENTRY"} {
		id := uuid.New()
		exec(`INSERT INTO channel(id,account_id,branch_id,type,identifier) VALUES($1,$2,$3,$4,$5)`, id, account, branch, kind, uuid.NewString())
		channels[kind] = id
	}
	taxID := func(value string) *string { return &value }
	tests := []struct {
		name      string
		label     string
		taxID     *string
		identity  string
		contact   string
		kind      string
		retired   bool
		merged    bool
		foreign   bool
		channel   string
		wantName  string
		wantLabel string
	}{
		{name: "matching", label: "Obra (5491155550199)", contact: "+5491155550199", wantName: "Obra", wantLabel: "Obra"},
		{name: "plus suffix", label: "Obra (+5491155550199)", contact: "+5491155550199", wantName: "Obra", wantLabel: "Obra"},
		{name: "different number", label: "Obra (5491155550100)", contact: "+5491155550199"},
		{name: "registered", label: "Account (5491155550199)", taxID: taxID("30712345671"), identity: "active", contact: "+5491155550199", wantLabel: "Account"},
		{name: "legacy fiscal profile", label: "Legacy (5491155550199)", taxID: taxID("20123456789"), contact: "+5491155550199", wantName: "Legacy", wantLabel: "Legacy"},
		{name: "disabled identity", label: "Disabled (5491155550199)", taxID: taxID("27123456789"), identity: "disabled", contact: "+5491155550199", wantName: "Disabled", wantLabel: "Disabled"},
		{name: "merged", label: "Merged (5491155550199)", contact: "+5491155550199", merged: true},
		{name: "retired contact", label: "Retired (5491155550199)", contact: "+5491155550199", retired: true},
		{name: "email contact", label: "Email (5491155550199)", contact: "buyer5491155550199@example.test", kind: "EMAIL"},
		{name: "foreign contact", label: "Foreign (5491155550199)", contact: "+5491155550199", foreign: true},
		{name: "empty result", label: " (5491155550199)", contact: "+5491155550199"},
		{name: "email request", label: "Email request (5491155550199)", contact: "+5491155550199", channel: "EMAIL", wantName: "Email request"},
		{name: "manual request", label: "Manual request (5491155550199)", contact: "+5491155550199", channel: "MANUAL_ENTRY", wantName: "Manual request"},
	}
	type fixture struct {
		client, rfq         uuid.UUID
		wantName, wantLabel string
	}
	fixtures := make([]fixture, 0, len(tests))
	for _, test := range tests {
		clientID, rfqID := uuid.New(), uuid.New()
		var mergedInto *uuid.UUID
		if test.merged {
			mergedInto = &survivor
		}
		exec(`INSERT INTO client(id,account_id,name,tax_id,merged_into) VALUES($1,$2,$3,$4,$5)`, clientID, account, test.label, test.taxID, mergedInto)
		if test.identity != "" {
			exec(`INSERT INTO customer_identity(account_id,tax_id,password_hash,disabled_at) VALUES($1,$2,'fixture',CASE WHEN $3 THEN now() END)`, account, test.taxID, test.identity == "disabled")
		}
		contactAccount, contactClient := account, clientID
		if test.foreign {
			contactAccount, contactClient = otherAccount, uuid.New()
			exec(`INSERT INTO client(id,account_id,name) VALUES($1,$2,'Foreign contact owner')`, contactClient, contactAccount)
		}
		kind := test.kind
		if kind == "" {
			kind = "WHATSAPP"
		}
		exec(`INSERT INTO client_contact(account_id,client_id,kind,value,source,retired_at) VALUES($1,$2,$3,$4,'CHANNEL',CASE WHEN $5 THEN now() END)`, contactAccount, contactClient, kind, test.contact, test.retired)
		channel := test.channel
		if channel == "" {
			channel = "WHATSAPP"
		}
		exec(`INSERT INTO rfq(id,account_id,branch_id,client_id,channel_id,client_label) VALUES($1,$2,$3,$4,$5,$6)`, rfqID, account, branch, clientID, channels[channel], test.label)
		wantName, wantLabel := test.wantName, test.wantLabel
		if wantName == "" {
			wantName = test.label
		}
		if wantLabel == "" {
			wantLabel = test.label
		}
		fixtures = append(fixtures, fixture{clientID, rfqID, wantName, wantLabel})
	}
	up := migrationUp(t, "00102_clean_legacy_whatsapp_labels.sql")
	for pass := range 2 {
		exec(up)
		for i, f := range fixtures {
			var name, label string
			if err := tx.QueryRow(ctx, `SELECT c.name,r.client_label FROM client c JOIN rfq r ON r.account_id=c.account_id AND r.client_id=c.id WHERE c.account_id=$1 AND c.id=$2 AND r.id=$3`, account, f.client, f.rfq).Scan(&name, &label); err != nil {
				t.Fatal(err)
			}
			if name != f.wantName || label != f.wantLabel {
				t.Errorf("pass %d, %s: name/label = %q/%q, want %q/%q", pass, tests[i].name, name, label, f.wantName, f.wantLabel)
			}
		}
	}
}
