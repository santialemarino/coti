package services

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

// Product copy, not documentation: an Argentine corralón reads it. This file is the API's
// counterpart to the web apps' es-AR catalog and the only Spanish in the backend.

const (
	orderChoicePrompt         = "¿Querés agregar lo que nos mandaste al pedido COT-%06d o hacer un pedido nuevo? Respondé 1 para agregarlo al anterior o 2 para uno nuevo."
	orderChoiceAcceptedPrompt = "¿Lo que nos mandaste es sobre tu compra COT-%06d o es un pedido nuevo? Respondé 1 si es sobre esa compra o 2 para un pedido nuevo."
	orderChoiceSellerNotice   = "Llegó información nueva. Falta que el cliente confirme si corresponde al pedido COT-%06d o a un pedido nuevo."
	orderChoicePrevious       = "El cliente eligió agregar esta información al pedido anterior:\n"
	orderChoiceInformation    = "Información recibida del cliente:\n"
	orderChoiceMaterialLine   = "• Cantidad: %s %s — %s\n"
	orderChoiceUnresolvedLine = "• %s (cantidad pendiente de confirmar)\n"
	mailActionFallback        = "Si el botón no funciona, copiá este enlace en tu navegador:"

	passwordResetSubject = "Restablecé tu contraseña"
	passwordResetHeading = "Restablecé tu contraseña"
	passwordResetAction  = "Elegir una contraseña nueva"
	passwordResetIgnore  = "Si no pediste este cambio, ignorá este correo: tu contraseña actual sigue funcionando."

	emailVerificationSubject = "Confirmá tu dirección de correo"
	emailVerificationHeading = "Confirmá tu dirección de correo"
	emailVerificationAction  = "Confirmar mi correo"

	emailChangedSubject = "Cambió la dirección de tu cuenta"
	emailChangedHeading = "Cambió la dirección de tu cuenta"
	// The old mailbox gets no other warning, so it says what the change implies and who to tell.
	emailChangedWarning = "Si no fuiste vos, quien lo hizo tenía tu contraseña: avisale al administrador de tu corralón para que revise el acceso a la cuenta."
	// An administrator made the change, so the warning says who to ask rather than what leaked.
	emailChangedByAdminWarning = "El cambio lo hizo un administrador de tu corralón. Si no lo esperabas, consultalo con él."

	inviteSubject = "Te invitaron a Coti"
	inviteHeading = "Te invitaron a Coti"
	inviteAction  = "Elegir mi contraseña"
	inviteIgnore  = "Si no esperabas esta invitación, ignorá este correo: nadie puede entrar con tu dirección sin este enlace."

	// Decision 79: the same fixed text goes to every unknown sender, so it reveals no profile data.
	contactNamePrompt = "Gracias por escribirnos. " + contactNameAsk
	contactNameAsk    = "Para registrar tus pedidos a tu nombre, respondé con «Nombre y apellido:» seguido de tu nombre completo."
	// Decision 94: the fixed receipt acknowledgement, once per order; a new sender gets it with the name question.
	orderAcknowledgement         = "Recibimos tu mensaje, un vendedor te responde a la brevedad."
	orderAcknowledgementWithName = orderAcknowledgement + " " + contactNameAsk

	// The fixed answers to a «VERIFICAR» message; none reveals whose account the code belongs to.
	whatsAppProofVerified = "Listo, verificamos este número. Ya podés volver al portal."
	whatsAppProofInvalid  = "Este código no es válido o ya venció. Pedí uno nuevo desde el portal."
	whatsAppProofTaken    = "Este número ya está verificado en otra cuenta, así que no lo agregamos. Si es un error, avisale al corralón."

	contactVerificationSubject = "Confirmá tu correo"
	contactVerificationHeading = "Confirmá tu correo"
	contactVerificationAction  = "Confirmar correo"
	contactVerificationIgnore  = "El enlace se puede usar una sola vez. Si no lo pediste, ignorá este correo."

	contactRecoverySubject = "Tu código para recuperar la cuenta"
	contactRecoveryHeading = "Recuperá tu cuenta"
	contactRecoveryIgnore  = "Si no lo pediste, ignorá este correo: nadie puede entrar sin el código."

	contactRegistrationLinkSubject = "Completá tus datos de facturación"
	contactRegistrationLinkHeading = "Completá tus datos de facturación"
	contactRegistrationLinkAction  = "Ingresar a mi cuenta"
	contactRegistrationSameAccount = "Si ya tenés una cuenta con tu CUIT/CUIL, usá esa misma cuenta y agregá el contacto con el que hiciste el pedido."
)

// contactNamePromptSubject names the supplier, never the platform, because the prompt answers mail
// the customer sent to the supplier's own mailbox.
func contactNamePromptSubject(supplier string) string {
	return "Tu pedido a " + supplier
}

// replySubject answers the customer's own subject as a mail client does, so their inbox keeps Coti's
// answer in the same conversation; fallback serves a mail that had none.
func replySubject(original, fallback string) string {
	subject := strings.Join(strings.Fields(original), " ")
	if subject == "" {
		return fallback
	}
	if utf8.RuneCountInString(subject) > maxReplySubjectRunes {
		subject = string([]rune(subject)[:maxReplySubjectRunes])
	}
	if replySubjectPrefix.MatchString(subject) {
		return subject
	}
	return "Re: " + subject
}

// maxReplySubjectRunes bounds a subject copied from inbound mail.
const maxReplySubjectRunes = 200

var replySubjectPrefix = regexp.MustCompile(`(?i)^(?:re|rta)\s*:`)

// contactVerificationIntro says what confirming the address does, naming the supplier it is for.
func contactVerificationIntro(supplier string) string {
	return "Confirmá esta dirección para asociarla a tu cuenta de cliente en " + supplier + "."
}

// contactRecoveryCodeIntro carries the one-use recovery code inside the mail's copy.
func contactRecoveryCodeIntro(supplier, code string) string {
	return "Tu código para recuperar tu cuenta de cliente en " + supplier + " es " + code + "."
}

// contactRegistrationIntro sends the customer to the account where billing data is completed.
func contactRegistrationIntro(supplier string) string {
	return "Para completar tus datos de facturación, ingresá a tu cuenta de cliente en " + supplier + " o creala."
}

// contactVerificationCode carries the one-use code that proves a phone.
func contactVerificationCode(code string) string {
	return "Tu código para confirmar tu teléfono es: " + code
}

// contactRecoveryCode carries the one-use code that recovers an account; it says what to do if the
// customer did not ask, since nobody else is told.
func contactRecoveryCode(code string) string {
	return "Tu código para recuperar tu cuenta es " + code + ". Si no lo pediste, ignorá este mensaje: nadie puede entrar sin el código."
}

// contactRegistrationLink sends a customer to the account where billing data is completed.
func contactRegistrationLink(link string) string {
	return "Para completar tus datos de facturación, ingresá a tu cuenta o creala en " + link + ". Si ya tenés una cuenta con tu CUIT/CUIL, usá esa misma cuenta y agregá el contacto con el que hiciste el pedido."
}

// passwordResetIntro greets the user by name and states what the link is for.
func passwordResetIntro(name string) string {
	return fmt.Sprintf("Hola %s, recibimos un pedido para restablecer la contraseña de tu cuenta.", name)
}

// passwordResetValidity states how long the link lasts, in whole hours or minutes.
func passwordResetValidity(minutes int) string {
	if minutes%60 == 0 && minutes >= 60 {
		hours := minutes / 60
		if hours == 1 {
			return "El enlace vence en 1 hora y se puede usar una sola vez."
		}
		return fmt.Sprintf("El enlace vence en %d horas y se puede usar una sola vez.", hours)
	}
	return fmt.Sprintf("El enlace vence en %d minutos y se puede usar una sola vez.", minutes)
}

// emailVerificationIntro greets the user and says what confirming is for.
func emailVerificationIntro(name string) string {
	return fmt.Sprintf("Hola %s, gracias por registrar tu corralón en Coti. Confirmá tu dirección para que podamos usarla con seguridad.", name)
}

// inviteIntro greets the invited user and says what the link is for.
func inviteIntro(name string) string {
	return fmt.Sprintf("Hola %s, te crearon una cuenta en Coti para trabajar con tu corralón. Elegí tu contraseña para entrar.", name)
}

// inviteValidity states how long the invite lasts, in whole days or hours, and that it works once.
func inviteValidity(hours int) string {
	const tail = " y se puede usar una sola vez. Si se vence, pedile a un administrador que te la reenvíe."
	switch {
	case hours == 24:
		return "La invitación vence en 1 día" + tail
	case hours%24 == 0 && hours > 24:
		return fmt.Sprintf("La invitación vence en %d días", hours/24) + tail
	case hours == 1:
		return "La invitación vence en 1 hora" + tail
	default:
		return fmt.Sprintf("La invitación vence en %d horas", hours) + tail
	}
}

// emailVerificationNewAddressIntro greets the user at the address their account just moved to.
func emailVerificationNewAddressIntro(name string) string {
	return fmt.Sprintf("Hola %s, la dirección de tu cuenta de Coti pasó a ser esta. Confirmala para que podamos usarla con seguridad.", name)
}

// emailChangedIntro tells the old address which address replaced it.
func emailChangedIntro(name, newEmail string) string {
	return fmt.Sprintf("Hola %s, la dirección de tu cuenta de Coti pasó a ser %s. Esta casilla ya no recibe los avisos de la cuenta.", name, newEmail)
}

// emailVerificationValidity states how long the link lasts, in whole hours or days.
func emailVerificationValidity(hours int) string {
	if hours%24 == 0 && hours >= 24 {
		days := hours / 24
		if days == 1 {
			return "El enlace vence en 1 día y se puede usar una sola vez."
		}
		return fmt.Sprintf("El enlace vence en %d días y se puede usar una sola vez.", days)
	}
	return fmt.Sprintf("El enlace vence en %d horas y se puede usar una sola vez.", hours)
}

// quoteOutcomeCopy words what a customer decided, for the seller who sent the quote. The reference
// carries the subject because a seller with several quotes out reads the list, not the mail.
func quoteOutcomeCopy(outcome domain.ClientQuoteOutcome) (subject, heading, body string) {
	switch {
	case outcome.Action == domain.ClientActionAccept && outcome.Unconfirmed:
		return fmt.Sprintf("%s: el cliente parece aceptar la cotización", outcome.Reference),
			"Confirmá la aceptación",
			fmt.Sprintf("Por WhatsApp, el cliente aceptó %s. Confirmala en el backoffice antes de "+
				"cobrar o facturar.", outcome.Reference)
	case outcome.Action == domain.ClientActionAccept && outcome.ByReply:
		return fmt.Sprintf("%s: el cliente aceptó la cotización", outcome.Reference),
			"Te aceptaron la cotización",
			fmt.Sprintf("El cliente aceptó %s por WhatsApp. Si no fue así, deshacelo desde el "+
				"backoffice mientras no esté cobrada ni facturada.", outcome.Reference)
	}
	if outcome.Action == domain.ClientActionAccept {
		return fmt.Sprintf("%s: el cliente aceptó la cotización", outcome.Reference),
			"Te aceptaron la cotización",
			fmt.Sprintf("El cliente aceptó %s. Entrá al backoffice para coordinar la entrega.",
				outcome.Reference)
	}
	return fmt.Sprintf("%s: el cliente rechazó la cotización", outcome.Reference),
		"Te rechazaron la cotización",
		fmt.Sprintf("El cliente rechazó %s. Si querés retomarla, reactivala desde el backoffice.",
			outcome.Reference)
}
