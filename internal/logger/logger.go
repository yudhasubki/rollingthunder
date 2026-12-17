package logger

import (
	"context"
	"fmt"
	"log/slog"
)

type Logger struct {
	ctx context.Context
}

func NewLogger() *Logger {
	return &Logger{}
}

func (logger *Logger) Start(ctx context.Context) {
	logger.ctx = ctx
}

func (logger *Logger) Info(message string) {
	slog.Info(message)
}

func (logger *Logger) Infof(message string, args ...interface{}) {
	slog.Info(fmt.Sprintf(message, args...))
}
