// Copyright (C) 2025 CypherGoat
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <http://www.gnu.org/licenses/>.

package views

// Status normalisation.
//
// The API passes each exchange's own status through unchanged
// (api repo: helpers.TrackTransaction → exchanges/*.go). The same word means
// different things at different exchanges: "sent" is "you sent your deposit"
// at CCE Cash but "payout sent, swap finished" at XMR2CEX; "pending" means
// "deposit received" at FixedFloat but "waiting" elsewhere. So statuses are
// mapped per provider first, then by keyword as a fallback for values an
// exchange has never documented.
//
// Sources for each table are noted inline: "code" means the value is defined
// in the API integration itself; "docs" means the exchange's public API
// documentation. Keep this in sync when an integration changes.

import (
	"strings"

	"github.com/CypherGoat/web/cmd/api"
)

// CGStatus is CypherGoat's own swap status.
type CGStatus string

const (
	StatusAwaitingDeposit CGStatus = "awaiting_deposit" // send your deposit
	StatusConfirming      CGStatus = "confirming"       // deposit seen, waiting for confirmations
	StatusExchanging      CGStatus = "exchanging"       // exchange is converting
	StatusSending         CGStatus = "sending"          // payout on its way
	StatusProcessing      CGStatus = "processing"       // in progress, exact stage unknown
	StatusCompleted       CGStatus = "completed"        // payout delivered
	StatusOnHold          CGStatus = "on_hold"          // paused: verification, AML or user choice needed
	StatusRefunded        CGStatus = "refunded"         // deposit returned
	StatusExpired         CGStatus = "expired"          // no (or late) deposit, order closed
	StatusFailed          CGStatus = "failed"           // exchange reported an error
	StatusUntracked       CGStatus = "untracked"        // the integration can't report live status
)

// changenowFamily: ChangeNOW-style vocabulary (docs). Also used by SimpleSwap,
// StealthEX, WizardSwap and Baltex, whose integrations finish on "finished".
var changenowFamily = map[string]CGStatus{
	"new":        StatusAwaitingDeposit,
	"pending":    StatusAwaitingDeposit, // Baltex's initial status
	"waiting":    StatusAwaitingDeposit,
	"confirming": StatusConfirming,
	"exchanging": StatusExchanging,
	"sending":    StatusSending,
	"finished":   StatusCompleted,
	"failed":     StatusFailed,
	"refunded":   StatusRefunded,
	"verifying":  StatusOnHold,
	"hold":       StatusOnHold,
	"expired":    StatusExpired,
}

// waitFamily: "wait / confirmation / success" vocabulary (docs), shared by
// Exolix, LetsExchange and GoDex.
var waitFamily = map[string]CGStatus{
	"wait":                 StatusAwaitingDeposit,
	"waiting":              StatusAwaitingDeposit,
	"new":                  StatusAwaitingDeposit,
	"confirmation":         StatusConfirming,
	"confirmed":            StatusExchanging,
	"exchanging":           StatusExchanging,
	"sending":              StatusSending,
	"transferring":         StatusSending,
	"sending_confirmation": StatusSending,
	"success":              StatusCompleted,
	"overdue":              StatusExpired,
	"refund":               StatusRefunded,
	"refunded":             StatusRefunded,
	"error":                StatusFailed,
	"aml_check_failed":     StatusOnHold,
	"overloaded":           StatusProcessing,
}

// ffFamily: FixedFloat (docs) and Bitania (code comment, same model).
// PENDING means the deposit was received. EMERGENCY needs the user to choose
// between continuing and a refund, so it's on hold rather than failed.
var ffFamily = map[string]CGStatus{
	"new":        StatusAwaitingDeposit,
	"pending":    StatusConfirming,
	"confirming": StatusConfirming,
	"exchange":   StatusExchanging,
	"exchanging": StatusExchanging,
	"withdraw":   StatusSending,
	"sending":    StatusSending,
	"done":       StatusCompleted,
	"expired":    StatusExpired,
	"refunded":   StatusRefunded,
	"emergency":  StatusOnHold,
}

// etzFamily: ETZ Swap TransactionResponse.status enum
// (https://api.etz-swap.com/v3/api-docs). A fresh, unpaid order is "deposit".
var etzFamily = map[string]CGStatus{
	"deposit":       StatusAwaitingDeposit,
	"confirmations": StatusConfirming,
	"confirmed":     StatusExchanging,
	"exchanging":    StatusExchanging,
	"sending":       StatusSending,
	"success":       StatusCompleted,
	"overdue":       StatusExpired,
	"refunded":      StatusRefunded,
}

var providerStatuses = map[string]map[string]CGStatus{
	"changenow":  changenowFamily,
	"simpleswap": changenowFamily,
	"stealthex":  changenowFamily,
	"wizardswap": changenowFamily,
	"baltex":     changenowFamily,

	"exolix":       waitFamily,
	"letsexchange": waitFamily,
	"godex":        waitFamily,
	"etzswap":      etzFamily,

	"fixedfloat": ffFamily,
	"bitania":    ffFamily,

	// Swapuz: strings are set by the API (exchanges/swapuz.go). Codes 1–4 have
	// empty cases there and fall through as "waiting", so "waiting" means
	// "in progress, stage unknown"; a new order is "Remaining to send funds".
	"swapuz": {
		"remaining to send funds": StatusAwaitingDeposit,
		"waiting":                 StatusProcessing,
		"transfering":             StatusSending,
		"complete":                StatusCompleted,
		"overdue":                 StatusExpired,
	},

	// CCE Cash: integer codes mapped to strings in exchanges/ccecash.go.
	// "sent" (2) means the user has sent the deposit; "waiting to receive" (3)
	// means the user is waiting for the payout.
	"ccecash": {
		"created":            StatusAwaitingDeposit,
		"waiting to send":    StatusAwaitingDeposit,
		"sent":               StatusConfirming,
		"waiting to receive": StatusSending,
		"completed":          StatusCompleted,
		"refunded":           StatusRefunded,
		"frozen":             StatusOnHold,
		"expired":            StatusExpired,
		"abandoned":          StatusExpired,
	},

	// StereoSwap: integer codes mapped in exchanges/stereoswap.go.
	"stereoswap": {
		"created":               StatusAwaitingDeposit,
		"exchange confirmation": StatusConfirming,
		"process":               StatusExchanging,
		"success":               StatusCompleted,
		"expired":               StatusExpired,
		"error":                 StatusFailed,
		"paused":                StatusOnHold,
		"frozen":                StatusOnHold,
		"refund":                StatusRefunded,
	},

	// Priamex: integer codes mapped in exchanges/priamex.go (priamexStatusNames).
	"priamex": {
		"waiting":      StatusAwaitingDeposit,
		"confirmation": StatusConfirming,
		"transferring": StatusExchanging,
		"exchanging":   StatusExchanging,
		"sending":      StatusSending,
		"success":      StatusCompleted,
		"overdue":      StatusExpired,
		"frozen":       StatusOnHold,
		"problematic":  StatusOnHold,
		"refunded":     StatusRefunded,
	},

	// PegasusSwap: integer codes mapped in exchanges/pegasusswap.go.
	"pegasusswap": {
		"new":          StatusAwaitingDeposit,
		"confirmation": StatusConfirming,
		"exchanging":   StatusExchanging,
		"completed":    StatusCompleted,
	},

	// Swaponix: the raw value may be a word or its numeric code
	// (exchanges/swaponix.go: 6 = success, 7 = overdue, 10 = refunded).
	"swaponix": {
		"waiting":  StatusAwaitingDeposit,
		"success":  StatusCompleted,
		"6":        StatusCompleted,
		"overdue":  StatusExpired,
		"7":        StatusExpired,
		"refunded": StatusRefunded,
		"10":       StatusRefunded,
	},

	// XMR2CEX: "sent" is the final state (exchanges/xmr2cex.go).
	"xmr2cex": {
		"pending":          StatusAwaitingDeposit,
		"awaiting_payment": StatusAwaitingDeposit,
		"confirming":       StatusConfirming,
		"sending":          StatusSending,
		"sent":             StatusCompleted,
		"completed":        StatusCompleted,
	},

	// HoudiniSwap displayStatus (docs.houdini.com DisplayStatus enum). The
	// intermediary steps are the middle of a private route, so they read as
	// exchanging; only SENDING_TO_RECEIVER is the payout.
	"houdiniswap": {
		"waiting_for_deposit":         StatusAwaitingDeposit,
		"deposit_detected":            StatusConfirming,
		"exchange_in_progress":        StatusExchanging,
		"sending_to_intermediary":     StatusExchanging,
		"reached_intermediary":        StatusExchanging,
		"initiating_second_exchange":  StatusExchanging,
		"second_exchange_in_progress": StatusExchanging,
		"sending_to_receiver":         StatusSending,
		"new":                         StatusAwaitingDeposit,
		"waiting":                     StatusAwaitingDeposit,
		"confirming":                  StatusConfirming,
		"exchanging":                  StatusExchanging,
		"anonymizing":                 StatusExchanging,
		"sending":                     StatusSending,
		"swap_completed":              StatusCompleted,
		"finished":                    StatusCompleted,
		"expired":                     StatusExpired,
		"failed":                      StatusFailed,
		"refunded":                    StatusRefunded,
		"deleted":                     StatusExpired,
	},

	// Mobit: "complete" and "refunded" are final (exchanges/mobit.go).
	// "failed" is what Mobit reports for orders that were never paid
	// (20 of 22 orders in production), so it reads as expired.
	"mobit": {
		"wait":      StatusAwaitingDeposit,
		"receiving": StatusConfirming, // deposit seen, counting confirmations
		"queued":    StatusExchanging,
		"sending":   StatusSending,
		"refunding": StatusRefunded,
		"complete":  StatusCompleted,
		"refunded":  StatusRefunded,
		"failed":    StatusExpired,
	},

	// n.exchange order states (docs; RELEASE/COMPLETED/DONE final per code).
	"nexchange": {
		"initial":             StatusAwaitingDeposit,
		"unconfirmed payment": StatusConfirming,
		"paid unconfirmed":    StatusConfirming,
		"paid":                StatusExchanging,
		"pending kyc":         StatusOnHold,
		"pre-release":         StatusSending,
		"released":            StatusSending, // payout broadcast, not yet confirmed
		"release":             StatusCompleted,
		"completed":           StatusCompleted,
		"done":                StatusCompleted,
		"cancelled":           StatusExpired,
		"canceled":            StatusExpired,
		"initiated refund":    StatusRefunded,
		"refund failed":       StatusOnHold, // n.exchange retries the refund
		"refund":              StatusRefunded,
		"refunded":            StatusRefunded,
	},

	// Nanswap (docs; "completed" final per code).
	"nanswap": {
		"waiting":    StatusAwaitingDeposit,
		"exchanging": StatusExchanging,
		"sending":    StatusSending,
		"completed":  StatusCompleted,
		"error":      StatusFailed,
		"refunded":   StatusRefunded,
	},

	// BitXchange API v2 /statuses (bitxchange.io/docs/api-v2).
	"bitxchange": {
		"remaining": StatusAwaitingDeposit,
		"active":    StatusExchanging,
		"pay":       StatusSending,
		"completed": StatusCompleted,
		"expired":   StatusExpired,
		"refunded":  StatusRefunded,
		"hold":      StatusOnHold,
	},

	// FuguSwap runs the BitXchange backend (api.fuguswap.com/docs is titled
	// "BitXChange API"), where "active" means exchanging. Production shows
	// "Active" on open orders and no "Remaining", so it stays awaiting
	// deposit until a live order shows otherwise: the safe side to be wrong.
	"fuguswap": {
		"remaining": StatusAwaitingDeposit,
		"active":    StatusAwaitingDeposit,
		"pay":       StatusSending,
		"completed": StatusCompleted,
		"expired":   StatusExpired,
		"refunded":  StatusRefunded,
		"hold":      StatusOnHold,
	},

	// Xgram x-status (xgram.io/api/documentation). x-awaiting_funds is
	// documented as "deposit confirming", despite the name.
	"xgram": {
		"x-new":                 StatusAwaitingDeposit,
		"x-awaiting_funds":      StatusConfirming,
		"x-funds_received":      StatusExchanging,
		"x-processing_exchange": StatusExchanging,
		"x-transferring":        StatusSending,
		"x-completed":           StatusCompleted,
		"x-timeout":             StatusExpired,
		"x-error":               StatusFailed,
		"x-transfer_error":      StatusFailed,
		"x-returned":            StatusRefunded,
		"deposit_received":      StatusConfirming,
	},

	// AlfaCash (alfa.cash/developers, Order status). "pending" means paid
	// but waiting for manual processing, not awaiting deposit.
	"alfacash": {
		"new":         StatusAwaitingDeposit,
		"confirming":  StatusConfirming,
		"paid":        StatusExchanging,
		"in_progress": StatusExchanging,
		"pending":     StatusOnHold,
		"hold":        StatusOnHold,
		"incomplete":  StatusOnHold,
		"completed":   StatusCompleted,
		"canceled":    StatusExpired,
		"refunded":    StatusRefunded,
	},

	// BitcoinVN (bitcoinvn.io/api/doc, Deposits and order states). "pending"
	// means the deposit was detected but is not confirmed.
	"bitcoinvn": {
		"new":               StatusAwaitingDeposit,
		"pending":           StatusConfirming,
		"processing":        StatusExchanging,
		"settle_data_error": StatusOnHold,
		"on_hold":           StatusOnHold,
		"completed":         StatusCompleted,
		"canceled":          StatusExpired,
	},

	// Changee (changee.com/docs/api). EXPIRED and LESS are suspended orders
	// where funds did arrive (late, or short), so they need support.
	"changee": {
		"new":              StatusAwaitingDeposit,
		"waiting_deposit":  StatusAwaitingDeposit,
		"deposit_received": StatusConfirming,
		"exchanging":       StatusExchanging,
		"sending":          StatusSending,
		"success":          StatusCompleted,
		"time_expired":     StatusExpired,
		"failed":           StatusFailed,
		"sending_failed":   StatusFailed,
		"reverted":         StatusRefunded,
		"payment_halted":   StatusOnHold,
		"expired":          StatusOnHold,
		"less":             StatusOnHold,
	},

	// CoinCraddle (coincraddle.com/docs/api). Same API family as Changee,
	// but here waiting_deposit is documented as "deposit confirming".
	"coincraddle": {
		"new":                  StatusAwaitingDeposit,
		"waiting_deposit":      StatusConfirming,
		"deposit_received":     StatusExchanging,
		"exchanging":           StatusExchanging,
		"sending":              StatusSending,
		"success":              StatusCompleted,
		"time_expired":         StatusExpired,
		"payment_time_expired": StatusExpired,
		"failed":               StatusFailed,
		"sending_failed":       StatusFailed,
		"reverted":             StatusRefunded,
		"payment_halted":       StatusOnHold,
		"expired":              StatusOnHold,
		"less":                 StatusOnHold,
	},

	// QuickEx reports the latest meaningful order event "kind"
	// (quickex.io/docs/api-v2-orders, STATUS_BY_KIND).
	"quickex": {
		"creation_end":                                       StatusAwaitingDeposit,
		"incoming_funds_detected":                            StatusConfirming,
		"deposit_registered":                                 StatusExchanging, // QuickEx: "paid"
		"funds_withdrawal_start":                             StatusSending,
		"withdrawal_completed":                               StatusCompleted,
		"refund_requested":                                   StatusRefunded,
		"refund_completed":                                   StatusRefunded,
		"amlbot_aml_frozen_by_liquidity_provider":            StatusOnHold,
		"amlbot_kyc_initiated":                               StatusOnHold,
		"rate_mode_change_requested":                         StatusOnHold,
		"fixed_rate_high_volatility_detected":                StatusOnHold,
		"fixed_rate_slow_deposit_detected":                   StatusOnHold,
		"fixed_rate_wrong_deposit_amount_detected":           StatusOnHold,
		"fixed_rate_underperforming_trading_result_detected": StatusOnHold,
		"err_order_expired":                                  StatusExpired,
		"unknown":                                            StatusProcessing,
	},
}

// untrackedProviders can't report live status through the API today:
// ChangeHero's tracker never sets a status (exchanges/changehero.go) and
// THORChain is hard-coded to "Created" (helpers.TrackTransaction).
var untrackedProviders = map[string]bool{
	"changehero": true,
	"thorchain":  true,
}

// keywordStatus classifies an undocumented status by its words. Order
// matters: unpaid wording first, then terminal problems, then completion,
// then the stages from latest to earliest so "sending_confirmation" is
// sending, not confirming. When in doubt it errs towards awaiting deposit:
// telling a user we have their funds when we don't is the worse mistake.
func keywordStatus(s string) (CGStatus, bool) {
	s = strings.NewReplacer("_", " ", "-", " ").Replace(s)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(s, w) {
				return true
			}
		}
		return false
	}
	switch {
	case has("unpaid", "not paid", "no deposit", "not received", "to send funds"),
		has("wait", "await", "pending") && has("deposit", "payment", "funds") && !has("confirm"),
		s == "deposit":
		return StatusAwaitingDeposit, true
	case has("refund", "return"):
		return StatusRefunded, true
	case has("expire", "overdue", "cancel", "abandon", "timeout", "deleted"):
		return StatusExpired, true
	case has("fail", "error", "reject"):
		return StatusFailed, true
	case has("verif", "hold", "kyc", "aml", "frozen", "freeze", "paus", "suspend", "emergency", "problem", "review"):
		return StatusOnHold, true
	case has("finish", "complete", "success", "done"):
		return StatusCompleted, true
	case has("send", "sent", "withdraw", "payout", "transfer", "release"):
		return StatusSending, true
	case has("exchang", "swap", "process", "trade", "convert", "anonymi"):
		return StatusExchanging, true
	case has("confirm", "receiv", "detect", "paid", "deposited", "incoming", "credited"):
		return StatusConfirming, true
	case has("wait", "new", "creat", "pending", "initial", "remaining", "open"):
		return StatusAwaitingDeposit, true
	}
	return "", false
}

// NormalizeStatus maps a provider status onto CypherGoat's status set.
func NormalizeStatus(provider, raw string, done bool) CGStatus {
	p := strings.ToLower(strings.TrimSpace(provider))
	s := strings.ToLower(strings.TrimSpace(raw))

	var st CGStatus
	if table, ok := providerStatuses[p]; ok {
		st = table[s]
	}
	if st == "" && s != "" {
		st, _ = keywordStatus(s)
	}

	// The API marks some refunds as Done (Mobit, HoudiniSwap, Swaponix).
	// Never show those as a completed swap.
	if done {
		switch st {
		case StatusRefunded, StatusFailed, StatusExpired:
			return st
		}
		return StatusCompleted
	}

	if st == "" {
		if untrackedProviders[p] {
			return StatusUntracked
		}
		if s == "" || s == "created" {
			return StatusAwaitingDeposit
		}
		return StatusProcessing
	}
	if untrackedProviders[p] && st == StatusAwaitingDeposit {
		return StatusUntracked
	}
	return st
}

// TxStatus is the normalised status of a transaction.
func TxStatus(t api.Transaction) CGStatus {
	return NormalizeStatus(t.Provider, t.Status, t.Done)
}

// IsTerminal reports whether the swap will not change any more.
func (s CGStatus) IsTerminal() bool {
	switch s {
	case StatusCompleted, StatusRefunded, StatusExpired, StatusFailed:
		return true
	}
	return false
}

// IsProblem reports whether the user may need to act or contact support.
func (s CGStatus) IsProblem() bool {
	switch s {
	case StatusOnHold, StatusRefunded, StatusExpired, StatusFailed:
		return true
	}
	return false
}

// timelineStep is where a status sits on the 4-step timeline:
// 0 deposit, 1 confirming, 2 exchanging, 3 sending, 4 = all done.
func (s CGStatus) timelineStep() int {
	switch s {
	case StatusAwaitingDeposit, StatusUntracked:
		return 0
	case StatusConfirming:
		return 1
	case StatusExchanging, StatusProcessing:
		return 2
	case StatusSending:
		return 3
	case StatusCompleted:
		return 4
	case StatusExpired:
		return 0
	case StatusOnHold, StatusFailed, StatusRefunded:
		return 2
	}
	return 0
}

func statusHeadline(t api.Transaction) string {
	switch TxStatus(t) {
	case StatusCompleted:
		return "Swap complete"
	case StatusSending:
		return "Sending to your wallet"
	case StatusExchanging:
		return "Exchanging"
	case StatusProcessing:
		return "Swap in progress"
	case StatusConfirming:
		return "Deposit received, confirming"
	case StatusOnHold:
		return "On hold at " + t.Provider
	case StatusRefunded:
		return "Refunded"
	case StatusExpired:
		return "Swap expired"
	case StatusFailed:
		return "Swap failed"
	case StatusUntracked:
		return "Waiting for your deposit"
	}
	return "Waiting for your deposit"
}

func statusExplainer(t api.Transaction) string {
	switch TxStatus(t) {
	case StatusCompleted:
		return "Your coins have been sent to your address."
	case StatusSending:
		return "The exchange is sending your coins. This usually takes a few minutes."
	case StatusExchanging:
		return "Your deposit is confirmed and the exchange is converting it."
	case StatusProcessing:
		return "The exchange has your deposit and is working on the swap."
	case StatusConfirming:
		return "The exchange has seen your deposit and is waiting for network confirmations."
	case StatusOnHold:
		msg := t.Provider + " paused this swap, usually for a verification check or because it needs a decision from you. "
		if txHasTrackLink(t) {
			return msg + "Use \"Track on " + t.Provider + "\" above to see what they need, or message our support with your CypherGoat ID."
		}
		return msg + "Message our support with your CypherGoat ID and we'll help."
	case StatusRefunded:
		return "The exchange sent your deposit back. If you didn't expect this, contact support with your CypherGoat ID."
	case StatusExpired:
		return "No deposit arrived in time, so this order is closed. Don't send anything to its address. If you already sent funds, contact support with your CypherGoat ID."
	case StatusFailed:
		return t.Provider + " reported an error with this swap. Contact support with your CypherGoat ID and we'll help."
	case StatusUntracked:
		return "Send the amount above to this deposit address. " + t.Provider + " doesn't share live status with us, so this page won't change after you deposit: check your wallet for the payout."
	}
	return "Send the amount above to this deposit address."
}

// stepState returns "done", "current", "problem" or "todo" for timeline step i.
func stepState(i int, t api.Transaction) string {
	st := TxStatus(t)
	cur := st.timelineStep()
	if st.IsProblem() {
		switch {
		case i < cur:
			return "done"
		case i == cur:
			return "problem"
		}
		return "todo"
	}
	switch {
	case i < cur:
		return "done"
	case i == cur:
		return "current"
	}
	return "todo"
}
