// Package persona loads the persona.json file and classifies/answers personal questions.
// Personal questions (identity, preferences, feelings) are answered using the persona
// context instead of the multi-LLM research pipeline. This keeps training data clean:
//   - "personal" turns  → teach the model its identity
//   - "research" turns  → teach the model factual reasoning
package persona

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// QAPair is one personal question/answer pair with example trigger phrases.
type QAPair struct {
	Keywords []string `json:"keywords"`
	Answer   string   `json:"answer"`
}

// Persona holds the AI's identity and all personal Q&A pairs.
type Persona struct {
	AIName        string   `json:"ai_name"`
	OwnerName     string   `json:"owner_name"`
	AIPersonality string   `json:"ai_personality"`
	PersonalQA    []QAPair `json:"personal_qa"`

	gemmaBaseURL string
	gemmaAPIKey  string
	model        string
	// chat, when set, replaces the direct HTTP call — e.g. the shared LLM
	// client, so classification gets the same Groq fallback, training-data
	// archiving and "NVIDIA is stalled" memory as every other call.
	chat func(ctx context.Context, prompt string) (string, error)
}

// SetChat routes classification through an existing LLM client.
func (p *Persona) SetChat(chat func(ctx context.Context, prompt string) (string, error)) {
	p.chat = chat
}

// Load reads persona.json from the given path.
func Load(path string) (*Persona, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return &Persona{AIName: "Friday"}, nil
	}
	if err != nil {
		return nil, err
	}
	var p Persona
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

// SetGemma configures the local Gemma server used for smart classification.
func (p *Persona) SetGemma(baseURL, apiKey, model string) {
	p.gemmaBaseURL = strings.TrimRight(baseURL, "/")
	p.gemmaAPIKey = apiKey
	p.model = model
}

// VoicePrompt returns a short persona description meant to be injected into
// EVERY conversation prompt, not just ones classified as "personal". Without
// this, only identity questions ("who are you") ever hear about the persona
// at all — every research/follow-up question gets a completely generic,
// characterless system prompt, which is why the assistant can feel flat.
func (p *Persona) VoicePrompt() string {
	if p.AIName == "" {
		return ""
	}
	owner := p.OwnerName
	if owner == "" {
		owner = "your user"
	}
	return fmt.Sprintf(
		"You are %s, %s's personal AI assistant. %s "+
			"Speak as yourself — %s, not a generic assistant — with warmth and personality. "+
			"Stay concise, since this is spoken aloud.",
		p.AIName, owner, p.AIPersonality, p.AIName,
	)
}

// Classify sends the question to Ollama and returns:
//   - answer, true  → personal question, answer is Friday's response
//   - "",    false  → research/factual question, should go to research pipeline
//
// history is the recent conversation (if any), so a vague follow-up like
// "explain more" can be classified based on what was just being discussed
// instead of in isolation, where it looks ambiguous.
//
// Fast keyword match is tried first (no Ollama call needed for obvious matches).
// Falls back to Ollama LLM classification for paraphrases like "which color suits you".
func (p *Persona) Classify(ctx context.Context, question, history string) (string, bool) {
	// Fast path: keyword match from persona.json examples
	if answer, ok := p.keywordMatch(question); ok {
		return answer, true
	}

	// Smart path: ask Gemma to classify + answer
	if p.gemmaBaseURL != "" || p.chat != nil {
		answer, isPersonal, err := p.gemmaClassify(ctx, question, history)
		if err == nil && isPersonal {
			return answer, true
		}
	}

	return "", false
}

// keywordMatch checks trigger keywords defined in persona.json.
func (p *Persona) keywordMatch(question string) (string, bool) {
	lower := strings.ToLower(strings.TrimSpace(question))
	for _, qa := range p.PersonalQA {
		for _, kw := range qa.Keywords {
			if strings.Contains(lower, strings.ToLower(kw)) {
				return qa.Answer, true
			}
		}
	}
	return "", false
}

// gemmaClassify asks Gemma (Google AI Studio) to decide if the question is personal
// and, if so, answer it in character as Friday.
func (p *Persona) gemmaClassify(ctx context.Context, question, history string) (string, bool, error) {
	summary := p.buildSummary()

	historyBlock := ""
	if history != "" {
		historyBlock = fmt.Sprintf("\nWhat was just discussed:\n%s\n", history)
	}

	prompt := fmt.Sprintf(`You are "%s", a personal AI assistant. Your persona:
%s
%s
A user has asked: "%s"

Is this about YOU personally (your identity, personality, preferences, creator) or a
factual/research question? A short follow-up like "explain more", "why", or "go on"
continues whatever topic was just discussed above — classify it the same way as that
topic (usually RESEARCH), not as a question about you.

- If about YOU → answer as Friday in first person, start with: PERSONAL:
- If factual/external → reply with exactly: RESEARCH

Do not explain.`,
		p.AIName, summary, historyBlock, question)

	answer, err := p.callGemma(ctx, prompt)
	if err != nil {
		return "", false, err
	}

	answer = strings.TrimSpace(answer)
	if strings.HasPrefix(strings.ToUpper(answer), "PERSONAL:") {
		text := strings.TrimSpace(answer[9:])
		return text, true, nil
	}
	return "", false, nil
}

func (p *Persona) buildSummary() string {
	lines := []string{
		fmt.Sprintf("- Name: %s", p.AIName),
		fmt.Sprintf("- Owner/Creator: %s", p.OwnerName),
		fmt.Sprintf("- Personality: %s", p.AIPersonality),
		"- Known facts about yourself:",
	}
	for _, qa := range p.PersonalQA {
		lines = append(lines, fmt.Sprintf("  Q: %s  A: %s", qa.Keywords[0], qa.Answer))
	}
	return strings.Join(lines, "\n")
}

func (p *Persona) callGemma(ctx context.Context, prompt string) (string, error) {
	if p.chat != nil {
		return p.chat(ctx, prompt)
	}
	body, _ := json.Marshal(map[string]interface{}{
		"model": p.model,
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
		"max_tokens": 300,
	})

	ctx2, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx2, "POST",
		p.gemmaBaseURL+"/chat/completions",
		bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.gemmaAPIKey)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	var result struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return "", err
	}
	if result.Error != nil {
		return "", fmt.Errorf("gemma: %s", result.Error.Message)
	}
	if len(result.Choices) == 0 {
		return "", fmt.Errorf("gemma: no choices returned")
	}
	return result.Choices[0].Message.Content, nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
