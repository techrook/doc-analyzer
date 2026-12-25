package handlers

import (
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson/primitive"

	"doc-analyzer/database"
	"doc-analyzer/models"
	"doc-analyzer/queue"
)

func UploadDocument(c *gin.Context) {
	file, err := c.FormFile("document")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "No file provided"})
		return
	}

	// NEW: Capture the optional user prompt
	userPrompt := c.PostForm("prompt")

	// NEW: Validate file extension
	ext := strings.ToLower(filepath.Ext(file.Filename))
	allowedExts := map[string]bool{".txt": true, ".pdf": true, ".png": true, ".jpg": true, ".jpeg": true}
	if !allowedExts[ext] {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Unsupported file type. Use .txt, .pdf, .png, or .jpg"})
		return
	}

	if file.Size > 10*1024*1024 { // Increased to 10MB for images/PDFs
		c.JSON(http.StatusBadRequest, gin.H{"error": "File too large (max 10MB)"})
		return
	}

	tempPath := "./uploads/" + file.Filename
	if err := c.SaveUploadedFile(file, tempPath); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save file"})
		return
	}

	doc := models.Document{
		ID:         primitive.NewObjectID(),
		Filename:   file.Filename,
		UserPrompt: userPrompt, // NEW
		Status:     "pending",
		CreatedAt:  primitive.DateTime(time.Now().UnixMilli()),
	}

	_, err = database.DocCollection.InsertOne(c, doc)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save metadata"})
		return
	}

	if err := queue.EnqueueJob(doc.ID.Hex()); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to queue job"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":     "Document uploaded and queued for analysis",
		"document_id": doc.ID.Hex(),
	})
}

// GetDocumentStatus remains exactly the same as before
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