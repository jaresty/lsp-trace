package acquisition

import (
	context "context"
)

func cancellationReason(s string) bool {
	return s == context.Canceled.Error() || s == context.DeadlineExceeded.Error()
}
