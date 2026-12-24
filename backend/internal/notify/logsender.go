package notify

import (
	"context"
	"log/slog"
)

// LogSender logs emails instead of sending them (DRY_RUN_EMAIL).
type LogSender struct{ Log *slog.Logger }

// Send logs the subject and text body.
func (l LogSender) Send(_ context.Context, e Email) error {
	l.Log.Info("dry-run email: "+e.Subject, "subject", e.Subject, "body", e.Text)
	return nil
}
