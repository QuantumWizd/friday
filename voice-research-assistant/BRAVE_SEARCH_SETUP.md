# Brave Search API Setup

The voice research assistant uses the Brave Search API to perform web searches. This document explains how to get your free API key.

## Why Brave Search?

- **Free tier**: 2,000 queries per month (enough for your training data collection)
- **No CAPTCHA**: Unlike DuckDuckGo HTML scraping which gets blocked
- **Reliable JSON API**: Easy to parse and integrate
- **Privacy-focused**: No tracking or user profiling

## Getting Your API Key

1. **Sign up for Brave Search API**
   - Go to: https://brave.com/search/api/
   - Click "Get Started" or "Sign Up"
   - Create an account with your email

2. **Get your free API key**
   - After signing up, you'll receive an API key
   - Free tier includes 2,000 queries/month
   - No credit card required for free tier

3. **Add the API key to your .env file**
   ```bash
   BRAVE_SEARCH_API_KEY=your_api_key_here
   ```

4. **Restart Docker containers**
   ```bash
   cd voice-research-assistant
   docker-compose down
   docker-compose up -d
   ```

5. **Verify it's working**
   ```bash
   curl -X POST http://localhost:8080/api/research \
     -H "Content-Type: application/json" \
     -d '{"query": "what is golang"}'
   ```

## Usage Limits

- **Free tier**: 2,000 queries/month
- **Rate limit**: Approximately 1 query per second
- **For your use case**: This should be plenty for collecting training data

## Monitoring Usage

You can track your API usage in the Brave Search API dashboard after logging in at https://brave.com/search/api/

## Fallback Behavior

If you don't set a Brave Search API key, the system will use a placeholder search that returns example.com URLs. This won't work for real research, but the training data collection will still work for the LLM query generation and summarization tasks.

## Alternative: Paid Plans

If you need more than 2,000 queries/month, Brave offers paid tiers starting around $5-10/month for higher limits.
