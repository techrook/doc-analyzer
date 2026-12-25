# 📄 AI Document Analyzer

AI document analysis tool built with **Go**, **Redis**, **MongoDB**, and the **Groq API**. 

Upload text files, PDFs, or images, provide a custom prompt (context), and let the AI extract insights, summarize data, or answer specific questions—all processed asynchronously in the background.

## ✨ Features

- 📁 **Multi-Format Support**: Handles `.txt`, `.pdf`, `.png`, `.jpg`, and `.jpeg` files.
- 🧠 **Custom AI Prompts**: Users can inject specific context or questions (e.g., *"Extract all financial figures"*).
- ⚡ **Asynchronous Architecture**: Uses a **Redis** queue and background workers so the API never blocks, even during heavy AI processing.
- 👁️ **Vision AI Integration**: Extracts and analyzes text directly from images using Groq's Vision models (no local OCR dependencies required).
- 📊 **Flexible Storage**: Saves document metadata and AI analysis in **MongoDB**.
- 🎨 **Lightweight UI**: A clean, responsive frontend built with HTML, Vanilla JS, and Tailwind CSS (zero build step required).

## 🏗️ Architecture

1. **API Gateway (Gin)**: Receives the file and prompt, saves metadata to MongoDB, and pushes a job ID to Redis.
2. **Message Queue (Redis)**: Acts as a buffer, holding jobs until the worker is ready.
3. **Background Worker**: Pulls jobs from Redis, routes the extraction logic based on file type (PDF parsing vs. Image Base64 encoding), and calls the Groq API.
4. **AI Engine (Groq)**: Processes the extracted text/images using **Qwen 3.8 27B** (Text) or **Llama 3.2 Vision** (Images).
5. **Database (MongoDB)**: Updates the document record with the final AI analysis.
6. **Frontend**: Uses short-polling to check the status endpoint and displays the result to the user.

## 🛠️ Tech Stack

| Category | Technology |
| :--- | :--- |
| **Backend** | Go, Gin Framework |
| **Database** | MongoDB (Atlas or Local Docker) |
| **Queue** | Redis |
| **AI Provider** | Groq API (Qwen 3.8 27B, Llama 3.2 11B Vision) |
| **PDF Parsing** | `github.com/ledongthuc/pdf` |
| **Frontend** | HTML5, Vanilla JS, Tailwind CSS (CDN) |
| **DevOps** | Docker Compose (for local DBs) |

## 🚀 Getting Started

### Prerequisites
- [Go 1.21+](https://go.dev/dl/)
- [Docker & Docker Compose](https://docs.docker.com/get-docker/) (for local MongoDB and Redis)
- A free [Groq API Key](https://console.groq.com/)

### 1. Clone the Repository
```bash
git clone https://github.com/your-username/doc-analyzer.git
cd doc-analyzer
```

## 🚀 Getting Started
- myself
- qwen