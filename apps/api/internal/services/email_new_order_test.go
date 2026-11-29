package services

import "testing"

func TestEmailRequestsNewOrder(t *testing.T) {
	for _, tc := range []struct {
		body string
		want bool
	}{
		{"Es un pedido nuevo: 3 bolsas de cemento", true},
		{"Hola, necesito cotizar un pedido nuevo: 5 bolsas de cal", true},
		{"BUEN DÍA, quiero iniciar un nuevo pedido: 10 ladrillos", true},
		{"Otro pedido: 2 bolsas de cal", true},
		{"Cotizame un pedido aparte: 20 ladrillos", true},
		{"Hola\nEste es un pedido nuevo.\n3 bolsas de cemento", true},
		{"No es un pedido nuevo, agregá 2 bolsas al anterior", false},
		{"No quiero iniciar un nuevo pedido", false},
		{"¿Es un pedido nuevo?", false},
		{"Es un pedido nuevo?", false},
		{"Pedido nuevo no, continuamos el anterior", false},
		{"Otro pedido está pendiente de entrega", false},
		{"Pedido nuevo del viernes: agregá 2 bolsas", false},
		{"Si es un pedido nuevo, avisame", false},
		{"Agregá 2 bolsas al pedido nuevo de ayer", false},
		{"Agregá 3 bolsas\n> Es un pedido nuevo: 2 bolsas", false},
		{"Agregá 3 bolsas\n\nEl lunes, Camila escribió:\nEs un pedido nuevo: 2 bolsas", false},
		{"Agregá 3 bolsas\n--\nEs un pedido nuevo: 2 bolsas", false},
	} {
		t.Run(tc.body, func(t *testing.T) {
			if got := emailRequestsNewOrder(tc.body); got != tc.want {
				t.Fatalf("got %t, want %t", got, tc.want)
			}
		})
	}
}
