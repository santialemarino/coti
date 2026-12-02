// Command scheduled-job runs one unit of scheduled work and records what it swept.
//
// The deployment platform owns the schedule: one job component per task, each with its own cron
// and its own --job argument, so the frequency is configuration rather than a value compiled in.
//
// It builds no mailer. Correction learning may call the embedding provider, but a scheduled
// process still cannot reach a client: nothing goes out without a seller deciding it should.
//
//	go run ./cmd/scheduled-job --list
//	go run ./cmd/scheduled-job --job <name>
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/joho/godotenv"

	"github.com/santialemarino/coti/apps/api/internal/ai"
	aiprovider "github.com/santialemarino/coti/apps/api/internal/ai/provider"
	"github.com/santialemarino/coti/apps/api/internal/config"
	"github.com/santialemarino/coti/apps/api/internal/domain"
	"github.com/santialemarino/coti/apps/api/internal/repository"
	"github.com/santialemarino/coti/apps/api/internal/secrets"
	"github.com/santialemarino/coti/apps/api/internal/services"
	storageprovider "github.com/santialemarino/coti/apps/api/internal/storage/provider"
	"github.com/santialemarino/coti/apps/api/internal/whatsapp"
)

func main() {
	if err := run(); err != nil {
		slog.Error("scheduled job failed", slog.Any("error", err))
		os.Exit(1)
	}
}

func run() error {
	name := flag.String("job", "", "name of the job to run")
	list := flag.Bool("list", false, "print the registered jobs and exit")
	flag.Parse()
	// A stray argument is usually a mistyped flag, and silently ignoring it would run the wrong
	// job or none at all on a schedule nobody is watching.
	if flag.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", flag.Arg(0))
	}

	_ = godotenv.Load()
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, cfg.Job.Timeout)
	defer cancel()

	// The owner pool, deliberately: a sweep crosses every account, which is the case row level
	// security is switched on but not forced for.
	db, err := repository.NewDB(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer db.Close()
	usage := services.NewAIUsageService(db, repository.NewAIUsageRepository(),
		cfg.AI.UsageWriteTimeout, log)
	providers, err := aiprovider.Bind(cfg.AI, log, usage)
	if err != nil {
		return err
	}

	// Each scheduled task registers here from its own feature's ticket.
	corrections := repository.NewQuoteCorrectionRepository()
	correctionService := services.NewQuoteCorrectionService(db, corrections, providers.Embedder,
		cfg.QuoteCorrection, log)
	quality := repository.NewQuoteQualityRepository()
	qualityEvaluator := services.NewQuoteQualityService(db, quality).
		WithCorrectionLearning(correctionService)
	sends := repository.NewQuoteSendRepository()
	// The attachment sweep reads files, so it needs storage — the only job that does.
	objectStorage, err := storageprovider.Bind(cfg.Storage, log)
	if err != nil {
		return err
	}
	attachmentRepo := repository.NewRFQAttachmentRepository()
	channelSealer, err := secrets.NewAESGCM(cfg.Channel.EncryptionKey)
	if err != nil {
		return err
	}
	attachmentReader := services.NewRFQAttachmentService(db, attachmentRepo,
		objectStorage.Storage, cfg.Storage, nil).
		WithStoredReading(providers.Transcriber, cfg.RFQ.MaxTextCharacters,
			cfg.RFQ.MaxSpreadsheetRows).
		// A file a client sent by WhatsApp is fetched with its channel's token the first time it
		// is read, so the sweep needs the key that opens channel credentials.
		WithWhatsAppMedia(services.NewWhatsAppMediaSource(db, repository.NewChannelRepository(),
			attachmentRepo, channelSealer, whatsapp.NewMetaMediaFetcher(
				&http.Client{Timeout: cfg.WhatsApp.RequestTimeout}, cfg.WhatsApp.GraphAPIVersion),
			objectStorage.Storage, cfg.Storage.MaxFileSize)).
		WithTranscriptionVocabulary(services.NewTranscriptionVocabulary(db,
			repository.NewProductRepository(), log).For)
	// The sweep extracts, so it needs the RFQ engine the request path uses — the same extractor,
	// the same catalog matching, the same persistence. Reading a file and interpreting it are one
	// decision, and a second implementation of it here would be a second one to keep honest.
	rfqRepo := repository.NewRFQRepository()
	quoteRepo := repository.NewQuoteRepository()
	productRepo := repository.NewProductRepository()
	catalogSearch := services.NewCatalogSearchService(db, productRepo, providers.Embedder,
		cfg.Catalog)
	catalogMatch := services.NewCatalogMatchService(catalogSearch, cfg.Catalog).
		WithReviewer(ai.NewCatalogMatchReviewer(providers.Generator), log)
	rfqService := services.NewRFQService(db, rfqRepo, quoteRepo, sends,
		repository.NewQuoteAIGenerationRepository(), repository.NewChannelRepository(),
		repository.NewUserRepository(), ai.NewRFQExtractor(providers.Generator, cfg.RFQ.MaxItems),
		catalogMatch, log, cfg.RFQ).
		WithCorrectionMemory(correctionService)
	// A gathered WhatsApp order that named no material is filed as a message, as the API's sweep does.
	inboundMessageRepo := repository.NewInboundChannelMessageRepository()
	rfqService.WithInboundMessages(inboundMessageRepo).
		WithIntakeWindows(repository.NewRFQIntakeWindowRepository(), attachmentRepo, inboundMessageRepo, nil)
	// The same handler the API's ticker runs: the job is only its backstop.
	messageBatchRepo := repository.NewMessageBatchRepository()
	rfqService.WithOrderChoices(services.NewWhatsAppOrderChoices(db, repository.NewWhatsAppOrderChoiceRepository(), nil,
		services.NewConversationService(quoteRepo, sends, repository.NewQuoteMessageRepository(), messageBatchRepo, cfg.Conversation), nil, cfg.Conversation.OrderChoiceIdle, cfg.Conversation.OrderChoiceExpiry))
	var changeProposer domain.ChangeRequestHandler
	if providers.LanguageModelBound() {
		changeProposer = ai.NewChangeRequestHandler(providers.Generator)
	}
	batchChangeHandler := services.NewBatchChangeHandler(db, repository.NewAccountRepository(), quoteRepo,
		repository.NewQuoteMessageRepository(), messageBatchRepo,
		repository.NewHandlerDecisionRepository(), repository.NewProductPriceRepository(),
		repository.NewQuoteDiscountRepository(), repository.NewPromotionRepository(),
		repository.NewProductAlternativeRepository(), changeProposer, catalogMatch, services.BatchChangeHandlerConfig{
			ContextMessages: cfg.Conversation.ContextMessages, MaxOperations: cfg.RFQ.MaxItems}, log).
		WithReplyAcceptance(services.ReplyAcceptancePolicy(cfg.Conversation), sends,
			repository.NewClientActionRepository(), quoteRepo, nil).
		WithNewOrders(rfqService)
	jobs, err := services.NewJobService(db, repository.NewJobRunRepository(), log,
		services.NewQuoteCorrectionJob(corrections, providers.Embedder, cfg.QuoteCorrection),
		services.NewQuoteQualityJob(sends, qualityEvaluator, cfg.QuoteQuality),
		services.NewAttachmentExtractionJob(attachmentRepo, attachmentReader, rfqService,
			cfg.Attachment, log),
		services.NewCatalogEmbeddingJob(productRepo, services.NewCatalogEmbeddingService(db,
			repository.NewAccountRepository(), productRepo, providers.Embedder, cfg.Catalog),
			cfg.AI.EmbeddingsProvider != config.AIProviderDisabled),
		services.NewQuoteAutoArchiveJob(quoteRepo, rfqRepo, cfg.QuoteArchive,
			domain.ARCAEnvironment(strings.ToUpper(cfg.ARCA.Environment)), log),
		services.NewQuoteFollowupJob(quoteRepo, cfg.QuoteFollowup, log),
		services.NewConversationBatchJob(services.NewConversationBatchService(db,
			messageBatchRepo, batchChangeHandler, cfg.Conversation, nil, log)))
	if err != nil {
		return err
	}

	if *list {
		fmt.Println(strings.Join(jobs.Names(), "\n"))
		return nil
	}
	if *name == "" {
		return errors.New("--job is required; --list prints the registered jobs")
	}

	if _, err := jobs.Run(ctx, *name); err != nil {
		return err
	}
	return nil
}
