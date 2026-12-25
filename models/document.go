package models

import "go.mongodb.org/mongo-driver/bson/primitive"

type Document struct {
	ID             primitive.ObjectID `bson:"_id,omitempty" json:"id"`
	Filename       string             `bson:"filename" json:"filename"`
	UserPrompt     string             `bson:"user_prompt,omitempty" json:"user_prompt,omitempty"` // NEW
	Status         string             `bson:"status" json:"status"` 
	ExtractedText  string             `bson:"extracted_text,omitempty" json:"extracted_text,omitempty"`
	AIAnalysis     string             `bson:"ai_analysis,omitempty" json:"ai_analysis,omitempty"`
	CreatedAt      primitive.DateTime `bson:"created_at" json:"created_at"`
}