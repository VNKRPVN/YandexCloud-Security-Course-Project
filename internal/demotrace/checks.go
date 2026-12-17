package demotrace

// WebhookChecks projects the receiver's first terminal reason. Each earlier
// group must have passed for the verifier or transaction to reach that branch.
func WebhookChecks(reason string, transportRejected bool) []Check {
	checks := []Check{
		{"http", "skipped"}, {"headers", "skipped"}, {"hmac", "skipped"}, {"freshness", "skipped"},
		{"json", "skipped"}, {"dedup", "skipped"}, {"payment", "skipped"}, {"commit", "skipped"}, {"audit", "passed"},
	}
	stop := 8
	status := "skipped"
	switch {
	case transportRejected:
		stop, status = 0, "failed"
	case reason == "invalid_timestamp_header":
		stop, status = 1, "failed"
	case reason == "invalid_signature":
		stop, status = 2, "failed"
	case reason == "expired" || reason == "timestamp_in_future":
		stop, status = 3, "failed"
	case reason == "invalid_request":
		stop, status = 4, "failed"
	case reason == "duplicate":
		stop, status = 5, "duplicate"
	case reason == "event_id_conflict":
		stop, status = 5, "failed"
	case reason != "accepted":
		stop, status = 6, "failed"
	}
	for i := 0; i < stop; i++ {
		checks[i].Status = "passed"
	}
	if stop < 8 {
		checks[stop].Status = status
	}
	return checks
}
