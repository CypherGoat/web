package views

import "testing"

func TestNormalizeStatus(t *testing.T) {
	cases := []struct {
		provider, raw string
		done          bool
		want          CGStatus
	}{
		// ChangeNOW family
		{"ChangeNow", "waiting", false, StatusAwaitingDeposit},
		{"ChangeNow", "confirming", false, StatusConfirming},
		{"ChangeNow", "exchanging", false, StatusExchanging},
		{"ChangeNow", "sending", false, StatusSending},
		{"ChangeNow", "finished", true, StatusCompleted},
		{"ChangeNow", "verifying", false, StatusOnHold},
		{"SimpleSwap", "expired", false, StatusExpired},
		{"StealthEx", "refunded", false, StatusRefunded},
		{"WizardSwap", "failed", false, StatusFailed},
		{"Baltex", "finished", true, StatusCompleted},

		// wait/confirmation family
		{"Exolix", "wait", false, StatusAwaitingDeposit},
		{"Exolix", "confirmation", false, StatusConfirming},
		{"Exolix", "confirmed", false, StatusExchanging},
		{"Exolix", "success", true, StatusCompleted},
		{"Exolix", "overdue", false, StatusExpired},
		{"LetsExchange", "sending_confirmation", false, StatusSending},
		{"LetsExchange", "aml_check_failed", false, StatusOnHold},
		{"GoDex", "error", false, StatusFailed},
		{"ETZSwap", "success", true, StatusCompleted},

		// FixedFloat / Bitania: PENDING means deposit received
		{"FixedFloat", "NEW", false, StatusAwaitingDeposit},
		{"FixedFloat", "PENDING", false, StatusConfirming},
		{"FixedFloat", "EXCHANGE", false, StatusExchanging},
		{"FixedFloat", "WITHDRAW", false, StatusSending},
		{"FixedFloat", "DONE", true, StatusCompleted},
		{"FixedFloat", "EMERGENCY", false, StatusOnHold},
		{"Bitania", "CONFIRMING", false, StatusConfirming},
		{"Bitania", "EXPIRED", false, StatusExpired},

		// Swapuz: "waiting" is codes 1–4 (in progress), not a new order
		{"Swapuz", "Remaining to send funds", false, StatusAwaitingDeposit},
		{"Swapuz", "waiting", false, StatusProcessing},
		{"Swapuz", "Transfering", false, StatusSending},
		{"Swapuz", "Complete", true, StatusCompleted},
		{"Swapuz", "overdue", false, StatusExpired},

		// "sent" means opposite things
		{"CCECash", "sent", false, StatusConfirming},
		{"CCECash", "waiting to receive", false, StatusSending},
		{"CCECash", "abandoned", false, StatusExpired},
		{"XMR2CEX", "sent", true, StatusCompleted},

		// Refunds the API marks Done must not read as completed
		{"Mobit", "refunded", true, StatusRefunded},
		{"Mobit", "complete", true, StatusCompleted},
		{"HoudiniSwap", "REFUNDED", true, StatusRefunded},
		{"HoudiniSwap", "SWAP_COMPLETED", true, StatusCompleted},
		{"HoudiniSwap", "ANONYMIZING", false, StatusExchanging},
		{"Swaponix", "10", true, StatusRefunded},
		{"Swaponix", "6", true, StatusCompleted},
		{"Swaponix", "7", false, StatusExpired},
		{"Swaponix", "3", false, StatusProcessing},

		// Integer-coded providers
		{"Priamex", "Transferring", false, StatusExchanging},
		{"Priamex", "Problematic", false, StatusOnHold},
		{"PegasusSwap", "Confirmation", false, StatusConfirming},
		{"StereoSwap", "process", false, StatusExchanging},
		{"StereoSwap", "paused", false, StatusOnHold},
		{"nExchange", "PRE-RELEASE", false, StatusSending},
		{"nExchange", "RELEASE", true, StatusCompleted},

		// QuickEx event kinds fall back to keywords
		{"QuickEx", "DEPOSIT_CONFIRMED", false, StatusConfirming},
		{"QuickEx", "WITHDRAWAL_STARTED", false, StatusSending},
		{"QuickEx", "WITHDRAWAL_COMPLETED", true, StatusCompleted},
		{"QuickEx", "UNKNOWN", false, StatusProcessing},

		// Providers the API can't track live
		{"ChangeHero", "", false, StatusUntracked},
		{"THORChain", "Created", false, StatusUntracked},

		// Defaults
		{"BitXChange", "", false, StatusAwaitingDeposit},
		{"Xgram", "something new and odd", false, StatusAwaitingDeposit},
		{"FuguSwap", "zzz", false, StatusProcessing},
		{"Alfacash", "completed", true, StatusCompleted},
	}
	for _, c := range cases {
		if got := NormalizeStatus(c.provider, c.raw, c.done); got != c.want {
			t.Errorf("NormalizeStatus(%q, %q, %v) = %q, want %q", c.provider, c.raw, c.done, got, c.want)
		}
	}
}
