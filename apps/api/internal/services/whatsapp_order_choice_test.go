package services

import (
	"github.com/santialemarino/coti/apps/api/internal/domain"
	"testing"
)

func TestOrderChoiceReply(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{"el 1", "EXISTING"}, {"2, gracias", "NEW"}, {"Opción 2", "NEW"}, {"Sí, al anterior", "EXISTING"}, {"agregalo", "EXISTING"}, {"es sobre la compra", "EXISTING"},
		{"1", "EXISTING"}, {"2", "NEW"}, {"pedido nuevo", "NEW"},
		{"otro pedido", "NEW"}, {"al anterior", "EXISTING"},
		{"agregalo al pedido anterior", "EXISTING"},
		{"quiero 2 bolsas de cemento", ""}, {"si", ""},
		{"no quiero un pedido nuevo", ""}, {"¿otro pedido?", ""},
		{"nuevo", "NEW"}, {"¿nuevo?", ""}, {"2 bolsas", ""},
	} {
		if got := orderChoiceReply(tc.body); got != tc.want {
			t.Errorf("orderChoiceReply(%q) = %q, want %q", tc.body, got, tc.want)
		}
	}
}

func TestPotentialOrderRequest(t *testing.T) {
	for _, tc := range []struct {
		body string
		want bool
	}{
		{"Quiero 2 bolsas de cemento avellaneda 50kg", true},
		{"Necesito arena", true}, {"2 bolsas de cal", true},
		{"¿Cuándo llega el pedido?", false}, {"Gracias", false},
		{"Confirmo", false}, {"¿Tenés cemento?", false},
		{"Necesito hablar sobre el pedido", false}, {"Quiero saber cuándo entregan", false},
		{"Hola\nQuiero 2 bolsas de cemento", true}, {"Buenas, necesito hablar sobre el pedido", false},
		{"Quiero cancelar el pedido", false}, {"Quiero cambiar la cotización", false},
	} {
		if got := potentialOrderRequest(tc.body); got != tc.want {
			t.Errorf("potentialOrderRequest(%q) = %v, want %v", tc.body, got, tc.want)
		}
	}
}

func TestHoldsMaterial(t *testing.T) {
	for _, tc := range []struct {
		body string
		want bool
	}{
		{"Hola, te transferí 20000 pesos", false}, {"ya te transferí 20000 pesos", false}, {"te transferí 20000", false}, {"retiro a las 17", false}, {"gracias\nmañana paso", false}, {"no me llegaron las 10 bolsas de cemento", false}, {"confirmo", false}, {"¿Cuándo llega?", false}, {"gracias", false},
		{"10 bolsas de cal", true}, {"Necesito 20 bolsas de cal", true},
	} {
		if got := holdsMaterial(domain.InboundTextMessage{Body: tc.body}); got != tc.want {
			t.Errorf("holdsMaterial(%q)=%v", tc.body, got)
		}
	}
	if !holdsMaterial(domain.InboundTextMessage{Media: &domain.InboundMedia{}}) {
		t.Fatal("media must be retained")
	}
}
