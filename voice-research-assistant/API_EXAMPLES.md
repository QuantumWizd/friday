# API Examples

This document provides practical examples for using the Voice Research Assistant API.

## Prerequisites

Make sure the server is running:
```bash
make docker-up
# OR
make run
```

## Example Workflows

### 1. Research a Topic

**Request:**
```bash
curl -X POST http://localhost:8080/v1/research \
  -H "Content-Type: application/json" \
  -d '{
    "query": "What are the latest developments in AI agents?",
    "max_sources": 3
  }'
```

**Response:**
```json
{
  "summary": "Summary of the latest AI agent developments...",
  "citations": [
    {
      "url": "https://example.com/ai-agents-2024",
      "title": "AI Agents in 2024"
    }
  ],
  "draft_note": {
    "title": "AI Agents Development",
    "content": "Research summary with sources...",
    "sources": [...]
  }
}
```

### 2. Create a Draft Note

**Request:**
```bash
curl -X POST http://localhost:8080/v1/notes/drafts \
  -H "Content-Type: application/json" \
  -d '{
    "title": "AI Research Summary",
    "content": "Key findings from my research on AI agents...",
    "citations": [
      {
        "url": "https://example.com/article",
        "title": "Important Article"
      }
    ],
    "created_by": "researcher_1"
  }'
```

**Response:**
```json
{
  "id": "550e8400-e29b-41d4-a716-446655440000",
  "title": "AI Research Summary",
  "content": "Key findings...",
  "created_at": "2024-01-15T10:30:00Z",
  "created_by": "researcher_1",
  "status": "PENDING_APPROVAL"
}
```

### 3. Approve a Draft

**Request:**
```bash
DRAFT_ID="550e8400-e29b-41d4-a716-446655440000"

curl -X POST http://localhost:8080/v1/notes/drafts/$DRAFT_ID/approve \
  -H "Content-Type: application/json" \
  -d '{
    "approved_by": "manager_1"
  }'
```

**Response:**
```json
{
  "note_id": "660e8400-e29b-41d4-a716-446655440001",
  "version": 1
}
```

### 4. List All Notes

**Request:**
```bash
curl -X GET "http://localhost:8080/v1/notes?limit=10&offset=0"
```

**Response:**
```json
{
  "notes": [
    {
      "id": "660e8400-e29b-41d4-a716-446655440001",
      "created_at": "2024-01-15T10:35:00Z",
      "latest_version": 1
    }
  ],
  "limit": 10,
  "offset": 0
}
```

### 5. Search Notes

**Request:**
```bash
curl -X GET "http://localhost:8080/v1/notes?search=AI&limit=20"
```

### 6. Get a Specific Note

**Request:**
```bash
NOTE_ID="660e8400-e29b-41d4-a716-446655440001"

curl -X GET http://localhost:8080/v1/notes/$NOTE_ID
```

**Response:**
```json
{
  "note": {
    "id": "770e8400-e29b-41d4-a716-446655440002",
    "note_id": "660e8400-e29b-41d4-a716-446655440001",
    "version": 1,
    "title": "AI Research Summary",
    "content": "Key findings...",
    "created_at": "2024-01-15T10:35:00Z",
    "created_by": "manager_1"
  },
  "citations": [
    {
      "url": "https://example.com/article",
      "title": "Important Article"
    }
  ]
}
```

### 7. View Audit Logs

**Request:**
```bash
curl -X GET "http://localhost:8080/v1/audit?limit=50&offset=0"
```

**Response:**
```json
{
  "logs": [
    {
      "id": "880e8400-e29b-41d4-a716-446655440003",
      "created_at": "2024-01-15T10:30:00Z",
      "actor": "user",
      "action": "POST /v1/notes/drafts",
      "request_id": "req-123",
      "input_json": {...},
      "output_json": {...},
      "success": true
    }
  ],
  "limit": 50,
  "offset": 0
}
```

### 8. Trigger Daily Digest

**Request:**
```bash
curl -X POST http://localhost:8080/v1/jobs/daily-digest \
  -H "Content-Type: application/json" \
  -d '{
    "sources": [
      "https://news.ycombinator.com/rss",
      "https://example.com/blog/feed"
    ]
  }'
```

**Response:**
```json
{
  "drafts_created": 2,
  "drafts": [
    {
      "id": "990e8400-e29b-41d4-a716-446655440004",
      "title": "Daily Digest - HN",
      "content": "Summary...",
      "status": "PENDING_APPROVAL",
      "created_by": "system-digest"
    }
  ]
}
```

### 9. Health Check

**Request:**
```bash
curl -X GET http://localhost:8080/health
```

**Response:**
```
OK
```

## Complete Workflow Example

Here's a complete workflow from research to approved note:

```bash
#!/bin/bash

# 1. Research a topic
echo "Step 1: Researching topic..."
RESEARCH_RESPONSE=$(curl -s -X POST http://localhost:8080/v1/research \
  -H "Content-Type: application/json" \
  -d '{
    "query": "Latest trends in voice AI assistants",
    "max_sources": 3
  }')

echo "$RESEARCH_RESPONSE" | jq '.'

# 2. Create a draft from research
echo -e "\nStep 2: Creating draft note..."
DRAFT_RESPONSE=$(curl -s -X POST http://localhost:8080/v1/notes/drafts \
  -H "Content-Type: application/json" \
  -d '{
    "title": "Voice AI Assistant Trends",
    "content": "Research findings on voice AI...",
    "citations": [
      {"url": "https://example.com", "title": "Example Source"}
    ],
    "created_by": "researcher"
  }')

DRAFT_ID=$(echo "$DRAFT_RESPONSE" | jq -r '.id')
echo "Draft created with ID: $DRAFT_ID"

# 3. Approve the draft
echo -e "\nStep 3: Approving draft..."
APPROVE_RESPONSE=$(curl -s -X POST "http://localhost:8080/v1/notes/drafts/$DRAFT_ID/approve" \
  -H "Content-Type: application/json" \
  -d '{
    "approved_by": "manager"
  }')

NOTE_ID=$(echo "$APPROVE_RESPONSE" | jq -r '.note_id')
echo "Note created with ID: $NOTE_ID"

# 4. Retrieve the saved note
echo -e "\nStep 4: Retrieving saved note..."
curl -s -X GET "http://localhost:8080/v1/notes/$NOTE_ID" | jq '.'

# 5. View audit trail
echo -e "\nStep 5: Checking audit logs..."
curl -s -X GET "http://localhost:8080/v1/audit?limit=5" | jq '.logs[] | {action, success, created_at}'
```

## Error Handling

### Invalid Draft ID
```bash
curl -X POST http://localhost:8080/v1/notes/drafts/invalid-id/approve \
  -H "Content-Type: application/json" \
  -d '{"approved_by": "user"}'
```

**Response (400):**
```json
{
  "error": "invalid draft ID"
}
```

### Missing Required Fields
```bash
curl -X POST http://localhost:8080/v1/notes/drafts \
  -H "Content-Type: application/json" \
  -d '{
    "title": "Missing content field"
  }'
```

**Response (400):**
```json
{
  "error": "title and content are required"
}
```

### Note Not Found
```bash
curl -X GET http://localhost:8080/v1/notes/00000000-0000-0000-0000-000000000000
```

**Response (404):**
```json
{
  "error": "note not found"
}
```

## Testing with Different Tools

### Using HTTPie
```bash
# Install: pip install httpie

# Research
http POST :8080/v1/research query="AI trends" max_sources:=3

# Create draft
http POST :8080/v1/notes/drafts \
  title="My Note" \
  content="Content here" \
  citations:='[{"url":"https://example.com","title":"Example"}]' \
  created_by="user"
```

### Using Postman

1. Import these endpoints into Postman
2. Set base URL: `http://localhost:8080`
3. Create collections for each workflow
4. Use environment variables for IDs

### Using JavaScript/Node.js
```javascript
const axios = require('axios');

async function research() {
  const response = await axios.post('http://localhost:8080/v1/research', {
    query: 'Latest AI developments',
    max_sources: 5
  });

  console.log(response.data);
}

research();
```

### Using Python
```python
import requests

response = requests.post('http://localhost:8080/v1/research', json={
    'query': 'Latest AI developments',
    'max_sources': 5
})

print(response.json())
```

## Rate Limiting Considerations

Currently, the API does not implement rate limiting. For production deployments, consider:
- Adding rate limiting middleware
- Implementing per-user quotas
- Adding authentication/authorization

## Monitoring API Usage

Check audit logs to monitor API usage:
```bash
curl -s "http://localhost:8080/v1/audit?limit=100" | \
  jq '[.logs[] | {action, success}] | group_by(.action) | map({action: .[0].action, count: length})'
```

This will show a breakdown of API calls by endpoint.
