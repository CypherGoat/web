package views

import "testing"

// Statuses from each provider's API docs, so a mid-swap status we rarely
// store (the observed test mostly sees final states) still lands on the
// right stage. Sources: api.etz-swap.com/v3/api-docs,
// api-doc.letsexchange.io, wizardswap.io/api, docs.baltex.io,
// docs.n.exchange, mobit.exchange/api, xmr2cex.com/docs, docs.houdini.com,
// exolix.com/developers, api.godex.io/api, alfa.cash/developers,
// bitcoinvn.io/api/doc, bitxchange.io/docs/api-v2, xgram.io/api/documentation,
// changee.com/docs/api, coincraddle.com/docs/api, quickex.io/docs/api-v2-orders.
func TestNormalizeDocumentedStatuses(t *testing.T) {
	cases := []struct {
		provider, raw string
		want          CGStatus
	}{
		{"etzswap", "deposit", StatusAwaitingDeposit},
		{"etzswap", "confirmations", StatusConfirming},
		{"etzswap", "confirmed", StatusExchanging},
		{"etzswap", "exchanging", StatusExchanging},
		{"etzswap", "sending", StatusSending},
		{"etzswap", "success", StatusCompleted},
		{"etzswap", "overdue", StatusExpired},
		{"etzswap", "refunded", StatusRefunded},

		{"letsexchange", "wait", StatusAwaitingDeposit},
		{"letsexchange", "confirmation", StatusConfirming},
		{"letsexchange", "confirmed", StatusExchanging},
		{"letsexchange", "exchanging", StatusExchanging},
		{"letsexchange", "sending", StatusSending},
		{"letsexchange", "sending_confirmation", StatusSending},
		{"letsexchange", "success", StatusCompleted},
		{"letsexchange", "aml_check_failed", StatusOnHold},
		{"letsexchange", "overdue", StatusExpired},
		{"letsexchange", "error", StatusFailed},
		{"letsexchange", "refund", StatusRefunded},

		{"wizardswap", "waiting", StatusAwaitingDeposit},
		{"wizardswap", "confirming", StatusConfirming},
		{"wizardswap", "exchanging", StatusExchanging},
		{"wizardswap", "sending", StatusSending},
		{"wizardswap", "finished", StatusCompleted},
		{"wizardswap", "failed", StatusFailed},
		{"wizardswap", "refunded", StatusRefunded},
		{"wizardswap", "verifying", StatusOnHold},

		{"baltex", "pending", StatusAwaitingDeposit},
		{"baltex", "confirming", StatusConfirming},
		{"baltex", "exchanging", StatusExchanging},
		{"baltex", "sending", StatusSending},
		{"baltex", "finished", StatusCompleted},
		{"baltex", "failed", StatusFailed},
		{"baltex", "refunded", StatusRefunded},

		{"nexchange", "INITIAL", StatusAwaitingDeposit},
		{"nexchange", "UNCONFIRMED PAYMENT", StatusConfirming},
		{"nexchange", "PAID", StatusExchanging},
		{"nexchange", "PENDING KYC", StatusOnHold},
		{"nexchange", "PRE-RELEASE", StatusSending},
		{"nexchange", "RELEASED", StatusSending},
		{"nexchange", "COMPLETED", StatusCompleted},
		{"nexchange", "CANCELED", StatusExpired},
		{"nexchange", "INITIATED REFUND", StatusRefunded},
		{"nexchange", "REFUND FAILED", StatusOnHold},
		{"nexchange", "REFUNDED", StatusRefunded},

		{"mobit", "receiving", StatusConfirming},
		{"mobit", "queued", StatusExchanging},
		{"mobit", "sending", StatusSending},
		{"mobit", "refunding", StatusRefunded},
		{"mobit", "complete", StatusCompleted},
		{"mobit", "refunded", StatusRefunded},

		{"xmr2cex", "PENDING", StatusAwaitingDeposit},
		{"xmr2cex", "awaiting_payment", StatusAwaitingDeposit},
		{"xmr2cex", "CONFIRMING", StatusConfirming},
		{"xmr2cex", "SENDING", StatusSending},
		{"xmr2cex", "SENT", StatusCompleted},
		{"xmr2cex", "completed", StatusCompleted},

		{"houdiniswap", "WAITING_FOR_DEPOSIT", StatusAwaitingDeposit},
		{"houdiniswap", "DEPOSIT_DETECTED", StatusConfirming},
		{"houdiniswap", "EXCHANGE_IN_PROGRESS", StatusExchanging},
		{"houdiniswap", "SENDING_TO_INTERMEDIARY", StatusExchanging},
		{"houdiniswap", "REACHED_INTERMEDIARY", StatusExchanging},
		{"houdiniswap", "INITIATING_SECOND_EXCHANGE", StatusExchanging},
		{"houdiniswap", "SECOND_EXCHANGE_IN_PROGRESS", StatusExchanging},
		{"houdiniswap", "SENDING_TO_RECEIVER", StatusSending},
		{"houdiniswap", "SWAP_COMPLETED", StatusCompleted},
		{"houdiniswap", "EXPIRED", StatusExpired},
		{"houdiniswap", "FAILED", StatusFailed},
		{"houdiniswap", "REFUNDED", StatusRefunded},
		{"houdiniswap", "DELETED", StatusExpired},

		{"exolix", "wait", StatusAwaitingDeposit},
		{"exolix", "confirmation", StatusConfirming},
		{"exolix", "confirmed", StatusExchanging},
		{"exolix", "exchanging", StatusExchanging},
		{"exolix", "sending", StatusSending},
		{"exolix", "success", StatusCompleted},
		{"exolix", "overdue", StatusExpired},
		{"exolix", "refund", StatusRefunded},
		{"exolix", "refunded", StatusRefunded},

		{"godex", "wait", StatusAwaitingDeposit},
		{"godex", "confirmation", StatusConfirming},
		{"godex", "confirmed", StatusExchanging},
		{"godex", "exchanging", StatusExchanging},
		{"godex", "sending", StatusSending},
		{"godex", "sending_confirmation", StatusSending},
		{"godex", "success", StatusCompleted},
		{"godex", "overdue", StatusExpired},
		{"godex", "error", StatusFailed},
		{"godex", "refunded", StatusRefunded},

		{"alfacash", "new", StatusAwaitingDeposit},
		{"alfacash", "confirming", StatusConfirming},
		{"alfacash", "paid", StatusExchanging},
		{"alfacash", "in_progress", StatusExchanging},
		{"alfacash", "pending", StatusOnHold},
		{"alfacash", "hold", StatusOnHold},
		{"alfacash", "incomplete", StatusOnHold},
		{"alfacash", "completed", StatusCompleted},
		{"alfacash", "canceled", StatusExpired},
		{"alfacash", "refunded", StatusRefunded},

		{"bitcoinvn", "new", StatusAwaitingDeposit},
		{"bitcoinvn", "pending", StatusConfirming},
		{"bitcoinvn", "processing", StatusExchanging},
		{"bitcoinvn", "settle_data_error", StatusOnHold},
		{"bitcoinvn", "on_hold", StatusOnHold},
		{"bitcoinvn", "completed", StatusCompleted},
		{"bitcoinvn", "canceled", StatusExpired},

		{"bitxchange", "remaining", StatusAwaitingDeposit},
		{"bitxchange", "active", StatusExchanging},
		{"bitxchange", "pay", StatusSending},
		{"bitxchange", "completed", StatusCompleted},
		{"bitxchange", "expired", StatusExpired},
		{"bitxchange", "refunded", StatusRefunded},
		{"bitxchange", "hold", StatusOnHold},

		{"xgram", "x-new", StatusAwaitingDeposit},
		{"xgram", "x-awaiting_funds", StatusConfirming},
		{"xgram", "x-funds_received", StatusExchanging},
		{"xgram", "x-processing_exchange", StatusExchanging},
		{"xgram", "x-transferring", StatusSending},
		{"xgram", "x-completed", StatusCompleted},
		{"xgram", "x-timeout", StatusExpired},
		{"xgram", "x-error", StatusFailed},
		{"xgram", "x-transfer_error", StatusFailed},
		{"xgram", "x-returned", StatusRefunded},

		{"changee", "waiting_deposit", StatusAwaitingDeposit},
		{"changee", "deposit_received", StatusConfirming},
		{"changee", "exchanging", StatusExchanging},
		{"changee", "sending", StatusSending},
		{"changee", "success", StatusCompleted},
		{"changee", "time_expired", StatusExpired},
		{"changee", "failed", StatusFailed},
		{"changee", "sending_failed", StatusFailed},
		{"changee", "reverted", StatusRefunded},
		{"changee", "payment_halted", StatusOnHold},
		{"changee", "EXPIRED", StatusOnHold},
		{"changee", "LESS", StatusOnHold},

		{"coincraddle", "new", StatusAwaitingDeposit},
		{"coincraddle", "waiting_deposit", StatusConfirming},
		{"coincraddle", "deposit_received", StatusExchanging},
		{"coincraddle", "success", StatusCompleted},
		{"coincraddle", "payment_time_expired", StatusExpired},
		{"coincraddle", "LESS", StatusOnHold},

		{"quickex", "CREATION_END", StatusAwaitingDeposit},
		{"quickex", "INCOMING_FUNDS_DETECTED", StatusConfirming},
		{"quickex", "DEPOSIT_REGISTERED", StatusExchanging},
		{"quickex", "FUNDS_WITHDRAWAL_START", StatusSending},
		{"quickex", "WITHDRAWAL_COMPLETED", StatusCompleted},
		{"quickex", "REFUND_REQUESTED", StatusRefunded},
		{"quickex", "REFUND_COMPLETED", StatusRefunded},
		{"quickex", "AMLBOT_KYC_INITIATED", StatusOnHold},
		{"quickex", "RATE_MODE_CHANGE_REQUESTED", StatusOnHold},
		{"quickex", "FIXED_RATE_SLOW_DEPOSIT_DETECTED", StatusOnHold},
		{"quickex", "ERR_ORDER_EXPIRED", StatusExpired},
	}
	for _, c := range cases {
		if got := NormalizeStatus(c.provider, c.raw, false); got != c.want {
			t.Errorf("NormalizeStatus(%q, %q) = %q, want %q", c.provider, c.raw, got, c.want)
		}
	}
}

// An unpaid order must never read as "deposit received": that tells the
// user we have funds we don't. These go through the keyword fallback.
func TestKeywordFallbackUnpaid(t *testing.T) {
	unpaid := []string{
		"deposit", "awaiting_deposit", "waiting_deposit", "WAITING_FOR_DEPOSIT",
		"awaiting-payment", "pending_payment", "payment pending", "deposit_pending",
		"unpaid", "not_paid", "no_deposit", "waiting for funds", "new", "created",
	}
	for _, raw := range unpaid {
		if got := NormalizeStatus("someexchange", raw, false); got != StatusAwaitingDeposit {
			t.Errorf("NormalizeStatus(%q) = %q, want %q", raw, got, StatusAwaitingDeposit)
		}
	}
	confirming := []string{
		"deposit_received", "deposit_confirming", "DEPOSIT_DETECTED", "deposited",
		"incoming_funds", "waiting_deposit_confirmation", "paid", "confirming",
	}
	for _, raw := range confirming {
		if got := NormalizeStatus("someexchange", raw, false); got != StatusConfirming {
			t.Errorf("NormalizeStatus(%q) = %q, want %q", raw, got, StatusConfirming)
		}
	}
}
