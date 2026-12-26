// Swap flow pages: back link, address paste + format hint, deposit status
// polling. Presentation only; the server validates everything.
(function () {
    "use strict";

    // Network families → loose address patterns. A mismatch only shows a
    // hint; it never blocks submission.
    const EVM = /^0x[0-9a-fA-F]{40}$/;
    const PATTERNS = {
        btc: /^(bc1[02-9ac-hj-np-z]{11,71}|BC1[02-9AC-HJ-NP-Z]{11,71}|[13][1-9A-HJ-NP-Za-km-z]{25,34})$/,
        lightning: /^(ln(bc|tb)[0-9a-z]+|[^@\s]+@[^@\s]+\.[a-z]{2,})$/i,
        xmr: /^[48][1-9A-HJ-NP-Za-km-z]{94}([1-9A-HJ-NP-Za-km-z]{11})?$/,
        wow: /^W[1-9A-HJ-NP-Za-km-z]{96}$/,
        ltc: /^(ltc1[02-9ac-hj-np-z]{8,87}|[LM3][1-9A-HJ-NP-Za-km-z]{26,33})$/,
        doge: /^[DA9][1-9A-HJ-NP-Za-km-z]{25,34}$/,
        tron: /^T[1-9A-HJ-NP-Za-km-z]{33}$/,
        trx: /^T[1-9A-HJ-NP-Za-km-z]{33}$/,
        sol: /^[1-9A-HJ-NP-Za-km-z]{32,44}$/,
        eth: EVM, bsc: EVM, poly: EVM, arb: EVM, op: EVM, base: EVM, avax: EVM, etc: EVM, bnb: EVM,
    };

    function ready(fn) {
        if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", fn);
        else fn();
    }

    ready(function () {
        // Back link: return to the quotes if we came from them.
        document.querySelectorAll("a[data-back]").forEach(function (a) {
            a.addEventListener("click", function (e) {
                let sameOrigin = false;
                try { sameOrigin = document.referrer && new URL(document.referrer).origin === location.origin; } catch (err) { sameOrigin = false; }
                if (sameOrigin && history.length > 1) {
                    e.preventDefault();
                    history.back();
                }
            });
        });

        const input = document.getElementById("address");
        if (input) {
            const hint = document.getElementById("address-hint");
            const defaultHint = hint ? hint.textContent : "";
            const ticker = input.dataset.ticker;
            const network = input.dataset.network;
            const pattern = PATTERNS[network] || PATTERNS[ticker];
            const label = (ticker || "").toUpperCase() + (network && network !== ticker ? " (" + input.dataset.networkLabel + ")" : "");

            function check() {
                const v = input.value.trim();
                if (input.value !== v) input.value = v;
                if (!hint) return;
                if (!v || !pattern || v.length < 10) {
                    input.removeAttribute("aria-invalid");
                    hint.classList.remove("is-warning");
                    hint.textContent = defaultHint;
                    return;
                }
                if (pattern.test(v)) {
                    input.removeAttribute("aria-invalid");
                    hint.classList.remove("is-warning");
                    hint.textContent = cgT("addr_ok", "Format looks right. Check the first and last few characters match your wallet.");
                } else {
                    input.setAttribute("aria-invalid", "true");
                    hint.classList.add("is-warning");
                    hint.textContent = cgT("addr_bad", "This doesn't look like a %s address. Check it before you continue.", label);
                }
            }

            input.addEventListener("blur", check);
            input.addEventListener("paste", function () { setTimeout(check, 0); });
            input.addEventListener("input", function () {
                if (input.getAttribute("aria-invalid") === "true") check();
            });

            const paste = document.querySelector(".flow-paste");
            if (paste && navigator.clipboard && navigator.clipboard.readText && window.isSecureContext) {
                paste.hidden = false;
                paste.addEventListener("click", function () {
                    navigator.clipboard.readText().then(function (text) {
                        input.value = (text || "").trim();
                        check();
                        input.focus();
                    }, function () {
                        input.focus();
                    });
                });
            }

            // Prevent double-submits while the exchange creates the order.
            const form = input.form;
            if (form) {
                form.addEventListener("submit", function () {
                    const btn = form.querySelector("button[type=submit]");
                    if (btn) {
                        btn.setAttribute("aria-busy", "true");
                        btn.disabled = true;
                        const l = btn.querySelector(".flow-submit__label");
                        if (l) l.textContent = cgT("creating", "Creating swap…");
                    }
                });
            }
        }

        // ── Deposit page: poll status until done ─────────────
        const live = document.querySelector("[data-tx-live]");
        if (live && live.dataset.done !== "true") {
            const updated = document.getElementById("tx-updated");
            let last = Date.now();
            let failures = 0;

            function tick() {
                if (!updated) return;
                const s = Math.round((Date.now() - last) / 1000);
                updated.textContent = s < 5 ? cgT("upd_now", "Updated just now") : cgT("upd_ago", "Updated %ss ago", s);
            }

            function poll() {
                if (document.hidden) return;
                // X-Requested-With tells the gate this is the page's own
                // status check, not a page view (Tor Browser over plain-HTTP
                // onion may send no Fetch Metadata to say so).
                fetch(location.href, { headers: { "Accept": "text/html", "X-Requested-With": "fetch" }, cache: "no-store", credentials: "same-origin" })
                    .then(function (r) { return r.ok ? r.text() : Promise.reject(r.status); })
                    .then(function (html) {
                        failures = 0;
                        last = Date.now();
                        const doc = new DOMParser().parseFromString(html, "text/html");
                        const next = doc.querySelector("[data-tx-live]");
                        if (!next) return;
                        if (next.dataset.status !== live.dataset.status || next.dataset.done !== live.dataset.done) {
                            // Status changed: reload so every section reflects it.
                            location.reload();
                        }
                    })
                    .catch(function () { failures++; });
            }

            setInterval(tick, 1000);
            setInterval(function () {
                if (failures < 10) poll();
            }, 15000);
            document.addEventListener("visibilitychange", function () {
                if (!document.hidden) poll();
            });
        }
    });
})();
