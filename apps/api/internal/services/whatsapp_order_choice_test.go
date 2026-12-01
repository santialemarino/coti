package services

import "testing"

func TestOrderChoiceReply(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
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
