package handler

import (
	"encoding/json"
	"strconv"
	"testing"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

func TestClientResponses_IncludeDerivedFlags(t *testing.T) {
	for _, active := range []bool{false, true} {
		for name, response := range map[string]any{
			"summary": toClientSummaryResponse(domain.ClientSummary{Registered: active, NamePending: active}),
			"profile": toClientProfileResponse(domain.ClientProfile{Registered: active, NamePending: active}),
			"match":   toClientMatchResponse(domain.ClientMatch{Registered: active}),
		} {
			body, err := json.Marshal(response)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(body, &fields); err != nil {
				t.Fatal(err)
			}
			if string(fields["registered"]) != strconv.FormatBool(active) {
				t.Fatalf("%s registered = %s", name, body)
			}
			if name != "match" && string(fields["name_pending"]) != strconv.FormatBool(active) {
				t.Fatalf("%s name_pending = %s", name, body)
			}
		}
	}
}
