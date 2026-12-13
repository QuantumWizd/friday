package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/raghulr/voice-research-assistant/internal/models"
	"github.com/raghulr/voice-research-assistant/internal/storage"
)

type contextKey string

const RequestIDKey contextKey = "request_id"

type responseWriter struct {
	http.ResponseWriter
	statusCode int
	body       *bytes.Buffer
}

func (rw *responseWriter) WriteHeader(code int) {
	rw.statusCode = code
	rw.ResponseWriter.WriteHeader(code)
}

func (rw *responseWriter) Write(b []byte) (int, error) {
	rw.body.Write(b)
	return rw.ResponseWriter.Write(b)
}

func (rw *responseWriter) Flush() {
	if f, ok := rw.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap lets http.ResponseController reach the underlying writer (e.g. to
// extend the write deadline for long-lived streaming responses).
func (rw *responseWriter) Unwrap() http.ResponseWriter { return rw.ResponseWriter }

func AuditLogger(store *storage.Storage, logger *zap.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requestID := uuid.New().String()
			ctx := context.WithValue(r.Context(), RequestIDKey, requestID)
			r = r.WithContext(ctx)

			bodyBytes, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewBuffer(bodyBytes))

			var inputJSON map[string]interface{}
			if len(bodyBytes) > 0 {
				json.Unmarshal(bodyBytes, &inputJSON)
			}

			rw := &responseWriter{
				ResponseWriter: w,
				statusCode:     http.StatusOK,
				body:           &bytes.Buffer{},
			}

			start := time.Now()
			next.ServeHTTP(rw, r)
			duration := time.Since(start)

			var outputJSON map[string]interface{}
			if rw.body.Len() > 0 {
				json.Unmarshal(rw.body.Bytes(), &outputJSON)
			}

			success := rw.statusCode >= 200 && rw.statusCode < 400
			var errorText *string
			if !success && outputJSON != nil {
				if errMsg, ok := outputJSON["error"].(string); ok {
					errorText = &errMsg
				}
			}

			auditLog := &models.AuditLog{
				Actor:      "user",
				Action:     r.Method + " " + r.URL.Path,
				RequestID:  requestID,
				InputJSON:  inputJSON,
				OutputJSON: outputJSON,
				Success:    success,
				ErrorText:  errorText,
			}

			if err := store.LogAudit(context.Background(), auditLog); err != nil {
				logger.Error("failed to log audit", zap.Error(err))
			}

			logger.Info("request completed",
				zap.String("request_id", requestID),
				zap.String("method", r.Method),
				zap.String("path", r.URL.Path),
				zap.Int("status", rw.statusCode),
				zap.Duration("duration", duration),
			)
		})
	}
}

func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := r.Context().Value(RequestIDKey)
		if requestID == nil {
			requestID = uuid.New().String()
			r = r.WithContext(context.WithValue(r.Context(), RequestIDKey, requestID))
		}
		w.Header().Set("X-Request-ID", requestID.(string))
		next.ServeHTTP(w, r)
	})
}
