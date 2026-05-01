package observability

import (
	"io"

	"github.com/rs/zerolog"
)

func NewLogger(out io.Writer) zerolog.Logger {
	return zerolog.New(out).With().Timestamp().Logger()
}
