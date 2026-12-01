package services

import (
	"regexp"
	"strings"
)

const emailSeparateOrderNoun = `(?:nuevo pedido|pedido nuevo|otro pedido|pedido (?:aparte|separado|independiente))`

var explicitEmailOrder = regexp.MustCompile(
	`^(?:(?:hola|buen dia|buenas(?: tardes| noches)?)[,!:. ]+)?(?:` +
		`(?:(?:esto|este) es |es |se trata de |(?:quiero|necesito|solicito) (?:(?:hacer|iniciar|abrir|cotizar) )?|(?:cotizame|armame|abrime) )(?:un )?` + emailSeparateOrderNoun +
		`\b|` + emailSeparateOrderNoun + `(?:\s*[:.!]|\s*$))`)

// emailRequestsNewOrder recognizes affirmative declarations only in the sender's own reply.
func emailRequestsNewOrder(body string) bool {
	return requestsNewOrder(emailReplyText(body))
}

// requestsNewOrder recognizes an explicit affirmative request without classifying ordinary replies.
func requestsNewOrder(body string) bool {
	text := accentFolder.Replace(strings.ToLower(body))
	for _, line := range strings.Split(text, "\n") {
		line = strings.Join(strings.Fields(line), " ")
		if strings.Contains(line, "?") || strings.Contains(line, "¿") {
			continue
		}
		if matched := explicitEmailOrder.FindStringIndex(line); matched != nil {
			rest := strings.TrimLeft(line[matched[1]:], " ,:;.-")
			if rest != "no" && !strings.HasPrefix(rest, "no,") && !strings.HasPrefix(rest, "no es ") {
				return true
			}
		}
	}
	return false
}
