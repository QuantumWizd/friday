package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/raghulr/voice-research-assistant/internal/config"
	"github.com/raghulr/voice-research-assistant/internal/models"
	"github.com/raghulr/voice-research-assistant/internal/storage"

	"go.uber.org/zap"
)

func main() {
	// Command line flags
	taskType := flag.String("task", "", "Task type: search_query_generation, summarization, draft_proposal, knowledge_distillation (empty for all)")
	format := flag.String("format", "alpaca", "Export format: alpaca or chatml")
	outputDir := flag.String("output", "./training-data", "Output directory")
	validatedOnly := flag.Bool("validated", false, "Export only validated records")
	flag.Parse()

	// Initialize logger
	log, err := zap.NewProduction()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to initialize logger: %v\n", err)
		os.Exit(1)
	}
	defer log.Sync()

	// Load configuration
	cfg, err := config.Load()
	if err != nil {
		log.Fatal("Failed to load config", zap.Error(err))
	}

	// Connect to database
	ctx := context.Background()
	store, err := storage.New(ctx, cfg.Database.URL)
	if err != nil {
		log.Fatal("Failed to connect to database", zap.Error(err))
	}
	defer store.Close()

	// Create output directory
	if err := os.MkdirAll(*outputDir, 0755); err != nil {
		log.Fatal("Failed to create output directory", zap.Error(err))
	}

	// Determine which task types to export
	taskTypes := []models.TrainingDataType{}
	if *taskType == "" {
		taskTypes = []models.TrainingDataType{
			models.TrainingDataTypeSearchQuery,
			models.TrainingDataTypeSummarize,
			models.TrainingDataTypeProposeDraft,
			models.TrainingDataTypeKnowledge,
			models.TrainingDataTypeTradingDecision,
			models.TrainingDataTypeIntradayDecision,
		}
	} else {
		taskTypes = append(taskTypes, models.TrainingDataType(*taskType))
	}

	// Export each task type
	for _, tt := range taskTypes {
		log.Info("Exporting training data",
			zap.String("task_type", string(tt)),
			zap.String("format", *format))

		var data []byte
		var err error

		switch *format {
		case "alpaca":
			data, err = store.ExportTrainingDataAlpaca(ctx, &tt, *validatedOnly)
		case "chatml":
			data, err = store.ExportTrainingDataChatML(ctx, &tt, *validatedOnly)
		default:
			log.Fatal("Invalid format", zap.String("format", *format))
		}

		if err != nil {
			log.Fatal("Failed to export training data",
				zap.String("task_type", string(tt)),
				zap.Error(err))
		}

		// Write to file
		filename := fmt.Sprintf("%s_%s.json", tt, *format)
		filePath := filepath.Join(*outputDir, filename)

		if err := os.WriteFile(filePath, data, 0644); err != nil {
			log.Fatal("Failed to write file",
				zap.String("filepath", filePath),
				zap.Error(err))
		}

		log.Info("Exported training data",
			zap.String("task_type", string(tt)),
			zap.String("filepath", filePath),
			zap.Int("size", len(data)))
	}

	// Print statistics
	stats, err := store.GetTrainingDataStats(ctx)
	if err != nil {
		log.Error("Failed to get stats", zap.Error(err))
	} else {
		log.Info("Training data statistics",
			zap.Int("total_records", stats.TotalRecords),
			zap.Int("validated_records", stats.ValidatedRecords),
			zap.Int("rated_records", stats.RatedRecords),
			zap.Float64("average_rating", stats.AverageRating),
		)

		for taskType, count := range stats.ByTaskType {
			log.Info("Task type stats",
				zap.String("task_type", string(taskType)),
				zap.Int("count", count))
		}

		for model, count := range stats.ByModel {
			log.Info("Model stats",
				zap.String("model", model),
				zap.Int("count", count))
		}
	}

	log.Info("Export complete", zap.String("output_dir", *outputDir))
}
