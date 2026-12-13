// friday-voice-train: export training data and fine-tune the voice research model.
//
// Usage:
//
//	friday-voice-train export  --output ./data.jsonl [--validated]
//	friday-voice-train stats
//	friday-voice-train finetune [--output-name friday-voice] [--iters 600]
//
// Reads DATABASE_URL from the environment (same as the main server).
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/raghulr/voice-research-assistant/internal/storage"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Println("Usage: friday-voice-train <export|stats|finetune>")
		os.Exit(1)
	}

	switch os.Args[1] {
	case "export":
		runExport(os.Args[2:])
	case "stats":
		runStats(os.Args[2:])
	case "finetune":
		runFineTune(os.Args[2:])
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n", os.Args[1])
		os.Exit(1)
	}
}

func openStorage() (*storage.Storage, error) {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		return nil, fmt.Errorf("DATABASE_URL environment variable is not set")
	}
	return storage.New(context.Background(), dbURL)
}

func runExport(args []string) {
	fs := flag.NewFlagSet("export", flag.ExitOnError)
	output := fs.String("output", "./voice_training_data.jsonl", "Output JSONL file path")
	validated := fs.Bool("validated", false, "Export only human-validated records")
	_ = fs.Parse(args)

	store, err := openStorage()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	ctx := context.Background()
	data, err := store.ExportTrainingDataChatML(ctx, nil, *validated)
	if err != nil {
		fmt.Fprintf(os.Stderr, "export failed: %v\n", err)
		os.Exit(1)
	}

	if err := os.WriteFile(*output, data, 0644); err != nil {
		fmt.Fprintf(os.Stderr, "cannot write output file: %v\n", err)
		os.Exit(1)
	}

	lines := countLines(data)
	fmt.Printf("Exported %d records to %s\n", lines, *output)
}

func runStats(args []string) {
	fs := flag.NewFlagSet("stats", flag.ExitOnError)
	_ = fs.Parse(args)

	store, err := openStorage()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	ctx := context.Background()
	stats, err := store.GetTrainingDataStats(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "stats failed: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("=== Friday Voice Research — Training Data Stats ===")
	fmt.Printf("Total records:     %d\n", stats.TotalRecords)
	fmt.Printf("Validated records: %d\n", stats.ValidatedRecords)
	fmt.Printf("Rated records:     %d\n", stats.RatedRecords)
	fmt.Printf("Average rating:    %.2f / 5\n", stats.AverageRating)

	if len(stats.ByTaskType) > 0 {
		fmt.Println("\nBy task type:")
		for k, v := range stats.ByTaskType {
			fmt.Printf("  %-35s %d\n", k, v)
		}
	}
	if len(stats.ByModel) > 0 {
		fmt.Println("\nBy model:")
		for k, v := range stats.ByModel {
			fmt.Printf("  %-35s %d\n", k, v)
		}
	}
}

func runFineTune(args []string) {
	fs := flag.NewFlagSet("finetune", flag.ExitOnError)
	outputName := fs.String("output-name", "friday-voice", "Ollama model name to create")
	iters := fs.Int("iters", 600, "Training iterations")
	batchSize := fs.Int("batch-size", 4, "Batch size")
	validated := fs.Bool("validated", false, "Use only validated records")
	_ = fs.Parse(args)

	// Step 1: export to temp file
	tmpFile := filepath.Join(os.TempDir(), fmt.Sprintf("friday-voice-train-%d.jsonl", time.Now().UnixNano()))
	store, err := openStorage()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	ctx := context.Background()
	data, err := store.ExportTrainingDataChatML(ctx, nil, *validated)
	if err != nil {
		fmt.Fprintf(os.Stderr, "export failed: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(tmpFile, data, 0644); err != nil {
		fmt.Fprintf(os.Stderr, "cannot write temp file: %v\n", err)
		os.Exit(1)
	}
	lines := countLines(data)
	fmt.Printf("Exported %d records to %s\n", lines, tmpFile)

	if lines == 0 {
		fmt.Println("No training records found. Research some topics first!")
		os.Exit(1)
	}

	// Step 2: run shared fine_tune.py
	scriptPath := findScript("scripts/fine_tune.py")
	cmd := exec.Command("python3", scriptPath,
		"--data", tmpFile,
		"--output-name", *outputName,
		"--iters", fmt.Sprintf("%d", *iters),
		"--batch-size", fmt.Sprintf("%d", *batchSize),
	)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	fmt.Printf("\nStarting fine-tune: %d records, %d iters...\n", lines, *iters)
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "fine-tuning failed: %v\n", err)
		os.Exit(1)
	}

	// Step 3: import to Ollama
	ggufPath := fmt.Sprintf("./%s.q4_K_M.gguf", *outputName)
	modelfilePath := filepath.Join(os.TempDir(), "friday-voice-Modelfile")
	modelfileContent := fmt.Sprintf(`FROM %s
PARAMETER temperature 0.3
PARAMETER num_ctx 8192
SYSTEM "You are Friday, an expert research assistant that generates precise search queries, summarizes web content accurately, and drafts well-structured research notes."
`, ggufPath)

	if err := os.WriteFile(modelfilePath, []byte(modelfileContent), 0644); err != nil {
		fmt.Fprintf(os.Stderr, "cannot write Modelfile: %v\n", err)
		os.Exit(1)
	}

	modelTag := fmt.Sprintf("%s:latest", *outputName)
	fmt.Printf("\nImporting %s to Ollama as %s...\n", ggufPath, modelTag)
	ollamaCmd := exec.Command("ollama", "create", modelTag, "-f", modelfilePath)
	ollamaCmd.Stdout = os.Stdout
	ollamaCmd.Stderr = os.Stderr
	if err := ollamaCmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "ollama import failed: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("\n✅ Model %s is ready in Ollama!\n", modelTag)
	fmt.Printf("Update your .env: set OLLAMA_BASE_URL=http://localhost:11434 and LLM_MODEL=%s\n", modelTag)

	os.Remove(tmpFile)
}

func countLines(data []byte) int {
	count := 0
	for _, b := range data {
		if b == '\n' {
			count++
		}
	}
	return count
}

func findScript(rel string) string {
	cwd, _ := os.Getwd()
	for dir := cwd; dir != "/"; dir = filepath.Dir(dir) {
		candidate := filepath.Join(dir, rel)
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return rel
}
