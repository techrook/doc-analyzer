package handlers

import (
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"

	"doc-analyzer/database"
	"doc-analyzer/models"
	"doc-analyzer/queue"
)

type uploadResult struct {
	DocumentID string `json:"document_id,omitempty"`
	Filename   string `json:"filename"`
	Error      string `json:"error,omitempty"`
}

const maxFilesPerBatch = 10

func UploadDocument(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 50<<20)
	form, err := c.MultipartForm()
	if err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "Upload batch exceeds the 50 MB limit"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid multipart upload"})
		return
	}
	defer form.RemoveAll()

	files := append(form.File["document"], form.File["documents"]...)
	if len(files) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "No files provided"})
		return
	}
	if len(files) > maxFilesPerBatch {
		c.JSON(http.StatusBadRequest, gin.H{"error": "A batch can contain at most 10 files"})
		return
	}
	userPrompt := c.PostForm("prompt")

	allowedExts := map[string]bool{".txt": true, ".pdf": true, ".png": true, ".jpg": true, ".jpeg": true}
	for _, file := range files {
		ext := strings.ToLower(filepath.Ext(file.Filename))
		if !allowedExts[ext] {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": fmt.Sprintf("Unsupported file type for %q. Use .txt, .pdf, .png, .jpg, or .jpeg", file.Filename),
			})
			return
		}
		if file.Size > 10<<20 {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{
				"error": fmt.Sprintf("%q exceeds the 10 MB per-file limit", file.Filename),
			})
			return
		}
	}

	if err := os.MkdirAll("./uploads", 0750); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to prepare upload storage"})
		return
	}

	results := make([]uploadResult, 0, len(files))
	failed := false
	for _, file := range files {
		result := saveAndQueueUpload(c, file, userPrompt)
		results = append(results, result)
		if result.Error != "" {
			failed = true
		}
	}

	statusCode := http.StatusOK
	message := "Documents uploaded and queued for analysis"
	if failed {
		statusCode = http.StatusMultiStatus
		message = "Some files could not be uploaded or queued for analysis"
	}

	response := gin.H{"message": message, "documents": results}
	if len(results) == 1 && results[0].DocumentID != "" {
		response["document_id"] = results[0].DocumentID
	}
	c.JSON(statusCode, response)
}

func saveAndQueueUpload(c *gin.Context, file *multipart.FileHeader, userPrompt string) uploadResult {
	result := uploadResult{Filename: filepath.Base(file.Filename)}
	docID := primitive.NewObjectID()
	storedFilename := docID.Hex() + "-" + filepath.Base(file.Filename)
	storedPath := filepath.Join("uploads", storedFilename)

	if err := c.SaveUploadedFile(file, storedPath); err != nil {
		result.Error = fmt.Sprintf("Failed to save file: %v", err)
		return result
	}

	doc := models.Document{
		ID:         docID,
		Filename:   storedFilename,
		UserPrompt: userPrompt,
		Status:     "pending",
		CreatedAt:  primitive.DateTime(time.Now().UnixMilli()),
	}
	if _, err := database.DocCollection.InsertOne(c, doc); err != nil {
		os.Remove(storedPath)
		result.Error = fmt.Sprintf("Failed to save metadata: %v", err)
		return result
	}

	if err := queue.EnqueueJob(doc.ID.Hex()); err != nil {
		_, updateErr := database.DocCollection.UpdateOne(
			c,
			bson.M{"_id": doc.ID},
			bson.M{"$set": bson.M{"status": "failed"}},
		)
		result.Error = fmt.Sprintf("Failed to queue job: %v", err)
		if updateErr != nil {
			result.Error += fmt.Sprintf("; failed to mark document as failed: %v", updateErr)
		}
		return result
	}

	result.DocumentID = doc.ID.Hex()
	return result
}

func GetDocumentStatus(c *gin.Context) {
	docID := c.Param("id")
	objID, err := primitive.ObjectIDFromHex(docID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid ID"})
		return
	}

	var doc models.Document
	err = database.DocCollection.FindOne(c, map[string]interface{}{"_id": objID}).Decode(&doc)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Document not found"})
		return
	}

	c.JSON(http.StatusOK, doc)
}