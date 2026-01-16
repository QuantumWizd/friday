#!/bin/bash
# Quick script to check your training data collection progress

echo "=================================="
echo "Training Data Collection Progress"
echo "=================================="
echo ""

# Check if server is running
if ! curl -s http://localhost:8070/health > /dev/null 2>&1; then
    echo "❌ Server is not running!"
    echo "Start it with: make docker-up"
    exit 1
fi

echo "✅ Server is running"
echo ""

# Get statistics
echo "📊 Current Statistics:"
echo ""
STATS=$(curl -s http://localhost:8070/v1/training-data/stats)

echo "$STATS" | jq -r '
"Total Records: \(.total_records)
Validated: \(.validated_records)
Rated: \(.rated_records)
Average Rating: \(.average_rating)

By Task Type:
  Search Query: \(.by_task_type.search_query_generation // 0)
  Summarization: \(.by_task_type.summarization // 0)
  Draft Proposal: \(.by_task_type.draft_proposal // 0)

By Model:
  \(.by_model | to_entries | map("  \(.key): \(.value)") | join("\n"))
"
'

echo ""
echo "=================================="

# Calculate progress
TOTAL=$(echo "$STATS" | jq -r '.total_records')
TARGET=2000

if [ "$TOTAL" -lt 500 ]; then
    PHASE="Month 1-2: Initial Collection"
    NEXT="Keep using the app for research!"
elif [ "$TOTAL" -lt 1000 ]; then
    PHASE="Month 3-4: Quality Review"
    NEXT="Start rating and validating examples"
elif [ "$TOTAL" -lt 2000 ]; then
    PHASE="Month 5-6: Final Push"
    NEXT="Almost there! Keep collecting"
else
    PHASE="🎉 READY TO FINE-TUNE!"
    NEXT="Export data and start fine-tuning!"
fi

echo "Current Phase: $PHASE"
echo "Progress: $TOTAL / $TARGET ($(echo "scale=1; $TOTAL * 100 / $TARGET" | bc)%)"
echo "Next Step: $NEXT"
echo ""
echo "=================================="
