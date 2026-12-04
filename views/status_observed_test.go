package views

import "testing"

// Every provider/status pair stored in the API database as of 2026-11-20
// (SELECT provider, status, count(*) FROM transactions GROUP BY 1, 2).
// Done is false here: these check the mapping alone.
func TestNormalizeObservedStatuses(t *testing.T) {
	cases := []struct {
		provider, raw string
		want          CGStatus
	}{
		{"alfacash", "canceled", StatusExpired},                              // 46 rows
		{"alfacash", "completed", StatusCompleted},                           // 18 rows
		{"alfacash", "refunded", StatusRefunded},                             // 1 rows
		{"baltex", "finished", StatusCompleted},                              // 726 rows
		{"baltex", "pending", StatusAwaitingDeposit},                         // 333 rows
		{"baltex", "failed", StatusFailed},                                   // 13 rows
		{"baltex", "confirming", StatusConfirming},                           // 2 rows
		{"baltex", "", StatusAwaitingDeposit},                                // 1 rows
		{"bitania", "DONE", StatusCompleted},                                 // 721 rows
		{"bitania", "EXPIRED", StatusExpired},                                // 301 rows
		{"bitania", "NEW", StatusAwaitingDeposit},                            // 6 rows
		{"bitania", "COVERED", StatusProcessing},                             // 4 rows
		{"bitania", "EMERGENCY", StatusOnHold},                               // 3 rows
		{"bitcoinvn", "completed", StatusCompleted},                          // 518 rows
		{"bitcoinvn", "canceled", StatusExpired},                             // 223 rows
		{"bitcoinvn", "new", StatusAwaitingDeposit},                          // 18 rows
		{"bitxchange", "Expired", StatusExpired},                             // 514 rows
		{"bitxchange", "Completed", StatusCompleted},                         // 352 rows
		{"bitxchange", "Refunded", StatusRefunded},                           // 21 rows
		{"bitxchange", "Remaining", StatusAwaitingDeposit},                   // 8 rows
		{"bitxchange", "Hold", StatusOnHold},                                 // 1 rows
		{"ccecash", "completed", StatusCompleted},                            // 1660 rows
		{"ccecash", "expired", StatusExpired},                                // 203 rows
		{"ccecash", "waiting to send", StatusAwaitingDeposit},                // 114 rows
		{"ccecash", "refunded", StatusRefunded},                              // 1 rows
		{"changee", "new", StatusAwaitingDeposit},                            // 2 rows
		{"changee", "success", StatusCompleted},                              // 2 rows
		{"changee", "", StatusAwaitingDeposit},                               // 2 rows
		{"changee", "time_expired", StatusExpired},                           // 1 rows
		{"changehero", "", StatusUntracked},                                  // 43 rows
		{"changenow", "finished", StatusCompleted},                           // 298 rows
		{"changenow", "waiting", StatusAwaitingDeposit},                      // 220 rows
		{"changenow", "failed", StatusFailed},                                // 11 rows
		{"changenow", "refunded", StatusRefunded},                            // 1 rows
		{"etzswap", "success", StatusCompleted},                              // 996 rows
		{"etzswap", "overdue", StatusExpired},                                // 299 rows
		{"etzswap", "refunded", StatusRefunded},                              // 6 rows
		{"exolix", "success", StatusCompleted},                               // 1391 rows
		{"exolix", "overdue", StatusExpired},                                 // 421 rows
		{"exolix", "refunded", StatusRefunded},                               // 24 rows
		{"fixedfloat", "DONE", StatusCompleted},                              // 775 rows
		{"fixedfloat", "NEW", StatusAwaitingDeposit},                         // 466 rows
		{"fixedfloat", "EXPIRED", StatusExpired},                             // 176 rows
		{"fixedfloat", "PENDING", StatusConfirming},                          // 74 rows
		{"fixedfloat", "", StatusAwaitingDeposit},                            // 13 rows
		{"fixedfloat", "EXCHANGE", StatusExchanging},                         // 10 rows
		{"fixedfloat", "EMERGENCY", StatusOnHold},                            // 6 rows
		{"fuguswap", "Completed", StatusCompleted},                           // 150 rows
		{"fuguswap", "Expired", StatusExpired},                               // 91 rows
		{"fuguswap", "Refunded", StatusRefunded},                             // 20 rows
		{"fuguswap", "Hold", StatusOnHold},                                   // 3 rows
		{"fuguswap", "Active", StatusAwaitingDeposit},                        // 2 rows
		{"godex", "success", StatusCompleted},                                // 49 rows
		{"godex", "overdue", StatusExpired},                                  // 8 rows
		{"godex", "wait", StatusAwaitingDeposit},                             // 1 rows
		{"houdiniswap", "EXPIRED", StatusExpired},                            // 1 rows
		{"letsexchange", "overdue", StatusExpired},                           // 51 rows
		{"letsexchange", "success", StatusCompleted},                         // 46 rows
		{"letsexchange", "refund", StatusRefunded},                           // 1 rows
		{"letsexchange", "canceled", StatusExpired},                          // 1 rows
		{"majesticbank", "Waiting for funds", StatusAwaitingDeposit},         // 9 rows
		{"majesticbank", "Completed", StatusCompleted},                       // 3 rows
		{"majesticbank", "Processing payment", StatusExchanging},             // 1 rows
		{"mobit", "failed", StatusExpired},                                   // 20 rows
		{"mobit", "complete", StatusCompleted},                               // 1 rows
		{"mobit", "wait", StatusAwaitingDeposit},                             // 1 rows
		{"nanswap", "completed", StatusCompleted},                            // 21 rows
		{"nanswap", "waiting", StatusAwaitingDeposit},                        // 10 rows
		{"nanswap", "failed", StatusFailed},                                  // 2 rows
		{"nexchange", "COMPLETED", StatusCompleted},                          // 313 rows
		{"nexchange", "CANCELED", StatusExpired},                             // 192 rows
		{"nexchange", "", StatusAwaitingDeposit},                             // 1 rows
		{"nexchange", "PRE-RELEASE", StatusSending},                          // 1 rows
		{"pegasusswap", "Completed", StatusCompleted},                        // 3132 rows
		{"pegasusswap", "New", StatusAwaitingDeposit},                        // 717 rows
		{"pegasusswap", "Confirmation", StatusConfirming},                    // 74 rows
		{"pegasusswap", "Exchanging", StatusExchanging},                      // 6 rows
		{"pegasusswap", "", StatusAwaitingDeposit},                           // 3 rows
		{"priamex", "Success", StatusCompleted},                              // 44 rows
		{"priamex", "Overdue", StatusExpired},                                // 20 rows
		{"quickex", "WITHDRAWAL_COMPLETED", StatusCompleted},                 // 245 rows
		{"quickex", "CREATION_END", StatusAwaitingDeposit},                   // 227 rows
		{"quickex", "", StatusAwaitingDeposit},                               // 30 rows
		{"quickex", "FUNDS_WITHDRAWAL_START", StatusSending},                 // 16 rows
		{"quickex", "INCOMING_FUNDS_DETECTED", StatusConfirming},             // 11 rows
		{"quickex", "DEPOSIT_REGISTERED", StatusExchanging},                  // 10 rows
		{"quickex", "AMLBOT_AML_FROZEN_BY_LIQUIDITY_PROVIDER", StatusOnHold}, // 4 rows
		{"silkbyte", "success", StatusCompleted},                             // 7 rows
		{"silkbyte", "overdue", StatusExpired},                               // 4 rows
		{"simpleswap", "waiting", StatusAwaitingDeposit},                     // 2 rows
		{"simpleswap", "finished", StatusCompleted},                          // 2 rows
		{"stealthex", "finished", StatusCompleted},                           // 192 rows
		{"stealthex", "waiting", StatusAwaitingDeposit},                      // 74 rows
		{"stealthex", "expired", StatusExpired},                              // 25 rows
		{"stealthex", "failed", StatusFailed},                                // 4 rows
		{"stealthex", "sending", StatusSending},                              // 1 rows
		{"stealthex", "refunded", StatusRefunded},                            // 1 rows
		{"stereoswap", "success", StatusCompleted},                           // 49 rows
		{"stereoswap", "expired", StatusExpired},                             // 6 rows
		{"stereoswap", "created", StatusAwaitingDeposit},                     // 5 rows
		{"stereoswap", "process", StatusExchanging},                          // 1 rows
		{"swaponix", "overdue", StatusExpired},                               // 1 rows
		{"swapuz", "Complete", StatusCompleted},                              // 524 rows
		{"swapuz", "overdue", StatusExpired},                                 // 132 rows
		{"swapuz", "waiting", StatusProcessing},                              // 8 rows
		{"thorchain", "Created", StatusUntracked},                            // 4 rows
		{"wizardswap", "finished", StatusCompleted},                          // 392 rows
		{"wizardswap", "expired", StatusExpired},                             // 145 rows
		{"wizardswap", "", StatusAwaitingDeposit},                            // 107 rows
		{"wizardswap", "failed", StatusFailed},                               // 38 rows
		{"wizardswap", "refunded", StatusRefunded},                           // 2 rows
		{"wizardswap", "exchanging", StatusExchanging},                       // 1 rows
		{"xgram", "x-returned", StatusRefunded},                              // 1 rows
		{"xmr2cex", "PENDING", StatusAwaitingDeposit},                        // 35 rows
		{"xmr2cex", "SENT", StatusCompleted},                                 // 3 rows
	}
	for _, c := range cases {
		if got := NormalizeStatus(c.provider, c.raw, false); got != c.want {
			t.Errorf("NormalizeStatus(%q, %q) = %q, want %q", c.provider, c.raw, got, c.want)
		}
	}
}
