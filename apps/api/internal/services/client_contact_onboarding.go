package services

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
)

type contactOnboardingStore interface {
	CompleteNameRequest(context.Context, repository.Querier, uuid.UUID, uuid.UUID, domain.ChannelType, string, string) error
	QueueNameRequest(context.Context, repository.Querier, domain.InboundChannelRoute, domain.ChannelType, string) error
	AttachContactObservations(context.Context, repository.Querier, uuid.UUID, uuid.UUID, domain.ChannelType, string) error
	AssociateObservedRequests(context.Context, repository.Querier, uuid.UUID, domain.ChannelType, string) error
	ClaimNameRequest(context.Context, repository.Querier, domain.InboundChannelRoute, domain.ChannelType, string, time.Duration) (*uuid.UUID, error)
	FinishNameRequest(context.Context, repository.Querier, domain.InboundChannelRoute, uuid.UUID, string, bool) error
}

type inboundContactCompleter interface {
	CompleteInbound(context.Context, domain.InboundChannelRoute, domain.ChannelType, string, domain.ContactReplyContext) error
}

// namePromptSettings holds the delivery tuning of the name prompt outbox.
type namePromptSettings struct {
	// lease is how long a claimed prompt may stay in delivery before another claim takes it over.
	lease time.Duration
}

// WithMessaging enables fixed name prompts after messages and requests have been retained.
func (s *ClientContactService) WithMessaging(messenger domain.ContactMessenger, origins ...string) *ClientContactService {
	s.messenger = messenger
	if len(origins) > 0 {
		s.localOrigin = origins[0]
	}
	return s
}

// WithPromptLease lets a prompt stranded in delivery by a crash be claimed again after lease.
func (s *ClientContactService) WithPromptLease(lease time.Duration) *ClientContactService {
	s.prompts.lease = lease
	return s
}

// conversationSenderStore finds who wrote a conversation's messages and through which channel.
type conversationSenderStore interface {
	ConversationSender(ctx context.Context, q repository.Querier, accountID, branchID uuid.UUID, messageIDs []uuid.UUID) (*domain.ConversationSender, error)
}

type orderAcknowledgementStore interface {
	ClaimOrderAcknowledgement(context.Context, repository.Querier, domain.InboundChannelRoute, uuid.UUID) (bool, error)
}

type receiptReleaseStore interface {
	ReleaseOrderAcknowledgement(context.Context, repository.Querier, domain.InboundChannelRoute, uuid.UUID) error
}

// CompleteInbound associates retained requests and sends the sender's fixed replies: the receipt
// acknowledgement of a new order and an unknown sender's name question, as one message when both
// are due.
func (s *ClientContactService) CompleteInbound(ctx context.Context, route domain.InboundChannelRoute, kind domain.ChannelType, value string, reply domain.ContactReplyContext) error {
	store, ok := s.contacts.(contactOnboardingStore)
	if !ok {
		return nil
	}
	value, err := domain.NormalizeClientContact(kind, value)
	if err != nil {
		return nil
	}
	var id *uuid.UUID
	acknowledge := false
	err = s.db.InTenantTx(ctx, route.Tenant(), func(q repository.Querier) error {
		if err := store.AssociateObservedRequests(ctx, q, route.AccountID, kind, value); err != nil {
			return err
		}
		if s.messenger == nil || reply.Automated {
			return nil
		}
		var err error
		if id, err = store.ClaimNameRequest(ctx, q, route, kind, value, s.prompts.lease); err != nil {
			return err
		}
		if acknowledgements, ok := s.contacts.(orderAcknowledgementStore); ok && reply.ReceivedRFQ != nil {
			acknowledge, err = acknowledgements.ClaimOrderAcknowledgement(ctx, q, route, *reply.ReceivedRFQ)
		}
		return err
	})
	if err != nil || (id == nil && !acknowledge) {
		return err
	}
	message := domain.ContactMessage{AccountID: route.AccountID, BranchID: route.BranchID, ChannelID: route.ChannelID, Purpose: domain.ContactPurposeNameRequest, Kind: kind, To: value, Body: contactNamePrompt, InReplyTo: reply.MessageID, ReplySubject: reply.Subject}
	switch {
	case id != nil && acknowledge:
		message.Body = orderAcknowledgementWithName
	case acknowledge:
		message.Purpose, message.Body = domain.ContactPurposeAcknowledgement, orderAcknowledgement
	}
	reference, deliveryErr := s.messenger.SendContact(ctx, message)
	release, retryable := s.contacts.(receiptReleaseStore)
	retry := retryable && reply.RetryReceipt && acknowledge && deliveryErr != nil
	if id == nil && !retry {
		return nil
	}
	finishErr := s.db.InTenantTx(ctx, route.Tenant(), func(q repository.Querier) error {
		if retry {
			if err := release.ReleaseOrderAcknowledgement(ctx, q, route, *reply.ReceivedRFQ); err != nil {
				return err
			}
		}
		if id != nil {
			return store.FinishNameRequest(ctx, q, route, *id, reference, deliveryErr == nil)
		}
		return nil
	})
	if retry {
		return errors.Join(deliveryErr, finishErr)
	}
	return finishErr
}

type inboundNameReplyResolver interface {
	NameReply(context.Context, repository.Querier, domain.InboundChannelRoute, domain.ChannelType, string, string) (*domain.PendingNameRequest, string, error)
}

type pendingNameStore interface {
	MentionsCatalog(context.Context, repository.Querier, uuid.UUID, string) (bool, error)
	PendingNameRequest(context.Context, repository.Querier, domain.InboundChannelRoute, domain.ChannelType, string, []string, time.Duration, bool) (*domain.PendingNameRequest, error)
}

// AcknowledgeConversationOrder sends the receipt for an order a customer's conversation opened, to
// the sender of its latest message, exactly as a first message opening it would get.
func (s *ClientContactService) AcknowledgeConversationOrder(ctx context.Context, tenant domain.Tenant,
	messageIDs []uuid.UUID, rfqID uuid.UUID) error {
	store, ok := s.contacts.(conversationSenderStore)
	if !ok || len(messageIDs) == 0 {
		return nil
	}
	var sender *domain.ConversationSender
	if err := s.db.InTenantTx(ctx, tenant, func(q repository.Querier) error {
		var err error
		sender, err = store.ConversationSender(ctx, q, tenant.AccountID, tenant.BranchID, messageIDs)
		return err
	}); err != nil || sender == nil {
		return err
	}
	route := domain.InboundChannelRoute{AccountID: tenant.AccountID, BranchID: tenant.BranchID,
		ChannelID: sender.ChannelID, ChannelType: sender.ChannelType}
	reply := domain.ContactReplyContext{ReceivedRFQ: &rfqID}
	value := sender.SenderID
	if sender.ChannelType == domain.ChannelTypeWhatsApp {
		value = "+" + strings.TrimPrefix(value, "+")
	} else {
		reply.Automated = automatedEmailSender(value)
		reply.MessageID, reply.Subject = sender.EmailMessageID, sender.Subject
	}
	return s.CompleteInbound(ctx, route, sender.ChannelType, value, reply)
}

// NameReply returns the request a message answers with the sender's name, and that name, or nil when
// the message is not a name reply: no prompt is answerable, the text fails the reply rule, or it
// names something in the supplier's catalog.
func (s *ClientContactService) NameReply(ctx context.Context, q repository.Querier, route domain.InboundChannelRoute, kind domain.ChannelType, raw, text string) (*domain.PendingNameRequest, string, error) {
	store, ok := s.contacts.(pendingNameStore)
	if !ok {
		return nil, "", nil
	}
	name, ok := contactNameReply(text)
	if !ok {
		return nil, "", nil
	}
	value, err := domain.NormalizeClientContact(kind, raw)
	if err != nil {
		return nil, "", nil
	}
	destinations := []string{strings.ToLower(value)}
	if kind == domain.ChannelTypeWhatsApp {
		if destinations, err = domain.InboundSenderDestinations(kind, value); err != nil {
			return nil, "", nil
		}
	}
	pending, err := store.PendingNameRequest(ctx, q, route, kind, value, destinations, whatsAppServiceWindow, explicitlyNamesContact(text))
	if err != nil || pending == nil {
		return nil, "", err
	}
	if catalog, err := store.MentionsCatalog(ctx, q, route.AccountID, name); err != nil || catalog {
		return nil, "", err
	}
	return pending, name, nil
}
