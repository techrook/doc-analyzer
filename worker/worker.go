package worker

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ledongthuc/pdf"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"

	"doc-analyzer/config"
	"doc-analyzer/database"
	"doc-analyzer/models"
	"doc-analyzer/queue"
)

const maxGroqRetries = 5

var groqHTTPClient = &http.Client{Timeout: 60 * time.Second}

func StartProcessing() {
	log.Println("Worker started. Listening for jobs...")
	for {
		docID, err := queue.DequeueJob()
		if err != nil {
			continue
		}
		processDocument(docID)
	}
}

func processDocument(docID string) {
	objID, err := primitive.ObjectIDFromHex(docID)
	if err != nil {
		log.Printf("Invalid document ID %q: %v", docID, err)
		return
	}
	updateStatus(objID, "processing")

	doc, err := getDocument(objID)
	if err != nil {
		log.Printf("Failed to get document %s: %v", docID, err)
		updateStatus(objID, "failed")
		return
	}
	filePath := "./uploads/" + doc.Filename
	ext := strings.ToLower(filepath.Ext(filePath))

	var extractedText string
	var imageBase64 string
	var isImage bool = false

	// CLUE: Route extraction logic based on file extension
	switch ext {
	case ".txt":
		data, err := os.ReadFile(filePath)
		if err != nil {
			log.Printf("Failed to read txt: %v", err)
			updateStatus(objID, "failed")
			return
		}
		extractedText = string(data)

	case ".pdf":
		pdfFile, r, err := pdf.Open(filePath)
		if err != nil {
			log.Printf("Failed to open pdf: %v", err)
			updateStatus(objID, "failed")
			return
		}
		defer pdfFile.Close()
		var textBuilder strings.Builder
		totalPage := r.NumPage()
		for pageIndex := 1; pageIndex <= totalPage; pageIndex++ {
			p := r.Page(pageIndex)
			if p.V.IsNull() {
				continue
			}
			text, err := p.GetPlainText(nil)
			if err != nil {
				continue
			}
			textBuilder.WriteString(text + "\n")
		}
		extractedText = textBuilder.String()

	case ".png", ".jpg", ".jpeg":
		isImage = true
		data, err := os.ReadFile(filePath)
		if err != nil {
			log.Printf("Failed to read image: %v", err)
			updateStatus(objID, "failed")
			return
		}
		// CLUE: Convert image to Base64 Data URI for the Vision API
		mimeType := "image/jpeg"
		if ext == ".png" {
			mimeType = "image/png"
		}
		imageBase64 = fmt.Sprintf("data:%s;base64,%s", mimeType, base64.StdEncoding.EncodeToString(data))

	default:
		log.Printf("Unsupported document extension: %s", ext)
		updateStatus(objID, "failed")
		return
	}

	// Call Groq with the extracted data and user prompt
	analysis, err := analyzeWithGroq(extractedText, imageBase64, isImage, doc.UserPrompt)
	if err != nil {
		log.Printf("Groq API failed: %v", err)
		updateStatus(objID, "failed")
		return
	}

	// Save results
	_, err = database.DocCollection.UpdateOne(
		queue.Ctx,
		bson.M{"_id": objID},
		bson.M{"$set": bson.M{
			"status":         "completed",
			"extracted_text": extractedText, // Will be empty for images, which is fine
			"ai_analysis":    analysis,
		}},
	)
	if err != nil {
		log.Printf("Failed to save analysis for document %s: %v", docID, err)
		updateStatus(objID, "failed")
		return
	}
	log.Printf("Successfully processed document %s", docID)
}

func analyzeWithGroq(text string, imageBase64 string, isImage bool, userPrompt string) (string, error) {
	url := "https://api.groq.com/openai/v1/chat/completions"
	if config.AppConfig == nil || strings.TrimSpace(config.AppConfig.GroqAPIKey) == "" {
		return "", fmt.Errorf("Groq API key is not configured")
	}

	// CLUE: Dynamic prompt generation
	instruction := "You are an expert document analyzer."
	if userPrompt != "" {
		instruction = fmt.Sprintf("You are an expert document analyzer. The user specifically requested: '%s'. Answer based ONLY on the provided document.", userPrompt)
	} else {
		instruction = "Summarize the following content in 3 bullet points and extract any key entities (names, dates, amounts)."
	}

	var payload map[string]interface{}

	if isImage {
		// CLUE: Vision model payload structure (OpenAI compatible)
		payload = map[string]interface{}{
			"model": "qwen/qwen3.8-27b",
			"messages": []map[string]interface{}{
				{
					"role": "user",
					"content": []map[string]interface{}{
						{"type": "text", "text": instruction},
						{
							"type": "image_url",
							"image_url": map[string]string{
								"url": imageBase64,
							},
						},
					},
				},
			},
			"temperature": 0.3,
		}
	} else {
		// Standard text model payload
		payload = map[string]interface{}{
			"model": "qwen/qwen3.8-27b",
			"messages": []map[string]string{
				{"role": "system", "content": instruction},
				{"role": "user", "content": text},
			},
			"temperature": 0.3,
		}
	}

	jsonData, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("failed to encode Groq request: %w", err)
	}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequest("POST", url, bytes.NewReader(jsonData))
		if err != nil {
			return "", fmt.Errorf("failed to create Groq request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+config.AppConfig.GroqAPIKey)

		resp, err := groqHTTPClient.Do(req)
		if err != nil {
			return "", err
		}
		body, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			return "", fmt.Errorf("failed to read Groq response: %w", readErr)
		}

		if resp.StatusCode == http.StatusTooManyRequests && attempt < maxGroqRetries {
			delay := groqRetryDelay(resp.Header, body, attempt)
			log.Printf("Groq rate limit reached; retrying in %s (retry %d/%d)", delay, attempt+1, maxGroqRetries)
			time.Sleep(delay)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("Groq API error: %s", string(body))
		}

		var result struct {
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if err := json.Unmarshal(body, &result); err != nil {
			return "", fmt.Errorf("failed to decode Groq response: %w", err)
		}
		if len(result.Choices) == 0 {
			return "", fmt.Errorf("Groq API returned no choices")
		}
		if result.Choices[0].Message.Content == "" {
			return "", fmt.Errorf("Groq API returned empty content")
		}
		return result.Choices[0].Message.Content, nil
	}
}

func groqRetryDelay(headers http.Header, body []byte, retry int) time.Duration {
	if value := strings.TrimSpace(headers.Get("Retry-After")); value != "" {
		if delay, err := time.ParseDuration(value); err == nil && delay > 0 {
			return delay
		}
		if delay, err := time.ParseDuration(value + "s"); err == nil && delay > 0 {
			return delay
		}
		if retryAt, err := http.ParseTime(value); err == nil {
			if delay := time.Until(retryAt); delay > 0 {
				return delay
			}
		}
	}

	if value := strings.TrimSpace(headers.Get("x-ratelimit-reset-tokens")); value != "" {
		if delay, err := time.ParseDuration(value); err == nil && delay > 0 {
			return delay
		}
	}

	const retryMessage = "Please try again in "
	if _, remainder, found := strings.Cut(string(body), retryMessage); found {
		if fields := strings.Fields(remainder); len(fields) > 0 {
			if delay, err := time.ParseDuration(strings.TrimRight(fields[0], ".,;")); err == nil && delay > 0 {
				return delay
			}
		}
	}

	delay := time.Second * time.Duration(1<<retry)
	if delay > 30*time.Second {
		return 30 * time.Second
	}
	return delay
}

func updateStatus(id primitive.ObjectID, status string) {
	database.DocCollection.UpdateOne(queue.Ctx, bson.M{"_id": id}, bson.M{"$set": bson.M{"status": status}})
}

func getDocument(id primitive.ObjectID) (models.Document, error) {
	var doc models.Document
	err := database.DocCollection.FindOne(queue.Ctx, bson.M{"_id": id}).Decode(&doc)
	return doc, err
}
