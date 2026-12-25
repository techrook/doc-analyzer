package database

import (
	"context"
	"log"
	"time"

	"doc-analyzer/config"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

var MongoClient *mongo.Client
var DocCollection *mongo.Collection

func ConnectMongo() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	client, err := mongo.Connect(ctx, options.Client().ApplyURI(config.AppConfig.MongoURI))
	if err != nil {
		log.Fatalf("Failed to connect to MongoDB: %v", err)
	}

	MongoClient = client
	DocCollection = client.Database(config.AppConfig.DBName).Collection("documents")
	log.Println("Connected to MongoDB Atlas!")
}