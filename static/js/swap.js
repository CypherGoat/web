// CypherGoat swap widget. Progressive enhancement over a plain GET form.
// Swap logic lives on the server; this file only manages presentation:
// modes, coin picker, loading/error states and the quote list.
(function () {
    "use strict";

    function init() {
        const form = document.getElementById("swap-form");
        if (!form || form.dataset.enhanced) return;
        form.dataset.enhanced = "true";

        const $ = (id) => document.getElementById(id);
        const amount = $("amount");
        const est = $("estimated-amount");
        const modeInput = $("mode");
        const stage = $("estimate-stage");
        const results = $("swap-results");
        const container = $("estimate-container");
        const errBox = $("swap-error");
        const errTitle = $("swap-error-title");
        const errText = $("swap-error-text");
        const submitBtn = $("submit-button");
        const submitLabel = $("submit-label");
        const loadingStatus = $("loading-status");
        const picker = $("coin-picker");
        const search = $("coin-search");
        const list = $("coin-list");
        const emptyMsg = $("coin-empty");
        const flipBtn = $("swap-flip");
        const modeGroup = document.querySelector(".swap-mode");
        const modeHint = $("swap-mode-hint");
        const rateGroup = $("swap-rate");
        const sendRow = form.querySelector('.swap-row[data-side="send"]');
        const recvRow = form.querySelector('.swap-row[data-side="receive"]');
        const reduceMotion = window.matchMedia("(prefers-reduced-motion: reduce)");
        const coarse = window.matchMedia("(pointer: coarse)");

        let currentMode = "swap";
        let hasResults = false;
        let pickerSide = null;

        const track = (name) => {
            try { if (window.plausible) window.plausible(name); } catch (e) { /* analytics is optional */ }
        };

        // ── JS mode wiring: the no-JS datalist inputs stop submitting ──
        const nojs = $("nojs");
        if (nojs) nojs.remove();
        document.querySelectorAll(".coin-input-nojs").forEach((i) => {
            i.removeAttribute("name");
            i.disabled = true;
        });
        $("crypto-send").name = "coin1";
        $("crypto-receive").name = "coin2";

        // ── Coin state ───────────────────────────────────────────
        const options = Array.from(list.querySelectorAll(".coin-option"));

        function coinFromOption(btn) {
            return {
                ticker: btn.dataset.ticker,
                network: btn.dataset.network,
                name: btn.dataset.name,
                icon: btn.dataset.icon,
                note: btn.dataset.note,
                token: btn.dataset.token === "true",
                label: btn.dataset.label,
            };
        }

        function findOption(ticker, network) {
            return options.find((o) => o.dataset.ticker === ticker && o.dataset.network === network) ||
                options.find((o) => o.dataset.ticker === ticker);
        }

        const coins = {};
        ["send", "receive"].forEach((side) => {
            const opt = findOption($("crypto-" + side).value, $("network-" + side).value);
            if (opt) coins[side] = coinFromOption(opt);
        });

        function renderCoin(side) {
            const c = coins[side];
            if (!c) return;
            $("crypto-" + side).value = c.ticker;
            $("network-" + side).value = c.network;
            const trigger = $("coin-trigger-" + side);
            trigger.querySelector("img").src = c.icon;
            trigger.querySelector(".coin-trigger__ticker").textContent = c.ticker.toUpperCase();
            const note = trigger.querySelector(".coin-trigger__note");
            note.textContent = c.note;
            note.classList.toggle("is-network", c.token);
            trigger.setAttribute("aria-label", cgT(side === "send" ? "coin_send" : "coin_receive", "Coin to " + side) + ": " + c.label + ". " + cgT("change", "Change"));
        }

        // ── Helpers ──────────────────────────────────────────────
        function editableInput() {
            return currentMode === "pay" ? est : amount;
        }

        function computedInput() {
            return currentMode === "pay" ? amount : est;
        }

        // The computed field may carry a "~" estimate mark.
        function plainAmount(v) {
            return String(v || "").replace(/^~/, "");
        }

        function fixedRate() {
            const r = rateGroup && rateGroup.querySelector('input[name="rate"]:checked');
            return currentMode !== "pay" && !!r && r.value === "fixed";
        }

        function receiveLabel() {
            if (currentMode === "pay") return cgT("you_get_exact", "You get exactly");
            return fixedRate() ? cgT("you_get_fixed", "You get (fixed rate)") : cgT("you_get_est", "You get (estimated)");
        }

        function setBusy(busy) {
            submitBtn.setAttribute("aria-busy", busy ? "true" : "false");
            submitLabel.textContent = busy ? cgT("comparing", "Comparing rates…") : (hasResults ? cgT("refresh", "Refresh rates") : cgT("compare", "Compare rates"));
            results.setAttribute("aria-busy", busy ? "true" : "false");
        }

        function showError(title, text) {
            errTitle.textContent = title;
            errText.textContent = text || "";
            errBox.hidden = false;
        }

        function hideError() {
            errBox.hidden = true;
        }

        function setResultsVisible(visible) {
            stage.hidden = !visible;
            document.body.classList.toggle("results-active", visible);
        }

        function scrollToResults() {
            const behavior = reduceMotion.matches ? "auto" : "smooth";
            if (window.innerWidth < 1024) {
                stage.scrollIntoView({ behavior: behavior, block: "start" });
                return;
            }
            const layout = form.closest(".swap-layout");
            if (!layout) return;
            const top = layout.getBoundingClientRect().top + window.scrollY - 96;
            if (window.scrollY > top) window.scrollTo({ top: top, behavior: behavior });
        }

        function submitQuotes() {
            if (window.htmx) {
                window.htmx.trigger(form, "submit");
            } else {
                form.requestSubmit();
            }
        }

        function refetchIfShowing() {
            const v = parseFloat(editableInput().value);
            if (hasResults && v > 0) submitQuotes();
        }

        // ── Modes ────────────────────────────────────────────────
        function setMode(next) {
            if (next === currentMode) return;
            // Keep the same trade: the computed value becomes the new input.
            const carried = plainAmount(computedInput().value);
            currentMode = next;
            modeInput.value = next;
            modeGroup.dataset.mode = next;
            modeGroup.querySelectorAll("button").forEach((b) => {
                b.setAttribute("aria-checked", b.dataset.mode === next ? "true" : "false");
            });
            modeHint.hidden = next !== "pay";
            // "Receive exact" is always fixed-rate: no choice to offer.
            if (rateGroup) {
                rateGroup.hidden = next === "pay";
                rateGroup.disabled = next === "pay";
            }

            const editable = editableInput();
            const computed = computedInput();

            editable.readOnly = false;
            editable.removeAttribute("tabindex");
            editable.type = "number";
            editable.min = "0";
            editable.step = "any";
            editable.required = true;
            editable.name = "amount";
            editable.placeholder = "0.00";
            editable.setAttribute("aria-describedby", "swap-error");

            computed.readOnly = true;
            computed.tabIndex = -1;
            computed.type = "text";
            computed.required = false;
            computed.removeAttribute("name");
            computed.removeAttribute("min");
            computed.removeAttribute("step");
            computed.removeAttribute("aria-describedby");
            computed.placeholder = "—";

            editable.value = carried && parseFloat(carried) > 0 ? carried : "";
            computed.value = "";

            $("amount-label").textContent = next === "pay" ? cgT("you_send_est", "You send (estimated)") : cgT("you_send", "You send");
            $("estimated-label").textContent = receiveLabel();
            sendRow.classList.toggle("swap-row--readonly", next === "pay");
            recvRow.classList.toggle("swap-row--readonly", next !== "pay");

            hideError();
            container.innerHTML = "";
            const keep = hasResults;
            hasResults = false;
            setResultsVisible(false);
            setBusy(false);
            if (keep && parseFloat(editable.value) > 0) {
                hasResults = true;
                submitQuotes();
            }
        }

        modeGroup.addEventListener("click", (e) => {
            const b = e.target.closest("button[data-mode]");
            if (b) setMode(b.dataset.mode);
        });

        modeGroup.addEventListener("keydown", (e) => {
            if (e.key !== "ArrowLeft" && e.key !== "ArrowRight") return;
            e.preventDefault();
            const next = currentMode === "swap" ? "pay" : "swap";
            setMode(next);
            modeGroup.querySelector('button[data-mode="' + next + '"]').focus();
        });

        // ── Rate type: floating or fixed ─────────────────────────
        if (rateGroup) {
            rateGroup.addEventListener("change", () => {
                $("estimated-label").textContent = receiveLabel();
                computedInput().value = "";
                hideError();
                track(fixedRate() ? "Rate Fixed" : "Rate Floating");
                refetchIfShowing();
            });
            // Back/forward cache can restore a checked "fixed" radio.
            $("estimated-label").textContent = receiveLabel();
        }

        // ── Direction swap: keeps the amount, re-quotes if needed ──
        flipBtn.addEventListener("click", () => {
            const tmp = coins.send;
            coins.send = coins.receive;
            coins.receive = tmp;
            renderCoin("send");
            renderCoin("receive");
            // Reverse the trade: what you would have received is now what you send.
            const computedVal = plainAmount(computedInput().value);
            if (computedVal && parseFloat(computedVal) > 0) editableInput().value = computedVal;
            computedInput().value = "";
            flipBtn.classList.toggle("is-flipped");
            const rows = form.querySelector(".swap-rows");
            if (!reduceMotion.matches) {
                rows.classList.add("is-flipping");
                setTimeout(() => rows.classList.remove("is-flipping"), 160);
            }
            const live = $("cg-live");
            if (live) live.textContent = cgT("now_sending", "Now sending %s and receiving %s", coins.send.label, coins.receive.label);
            refetchIfShowing();
        });

        // ── Quote requests ───────────────────────────────────────
        form.addEventListener("htmx:configRequest", (e) => {
            const v = parseFloat(editableInput().value);
            if (!(v > 0)) {
                e.preventDefault();
                showError(cgT("enter_amount", "Enter an amount."), currentMode === "pay" ? cgT("enter_amount_pay", "Type how much should arrive.") : cgT("enter_amount_swap", "Type how much you want to send."));
                editableInput().setAttribute("aria-invalid", "true");
                editableInput().focus();
                return;
            }
            if (coins.send && coins.receive && coins.send.ticker === coins.receive.ticker && coins.send.network === coins.receive.network) {
                e.preventDefault();
                showError(cgT("same_coin", "Choose two different coins."), cgT("same_coin_sub", "You're sending and receiving the same coin on the same network."));
            }
        });

        editableInputListener(amount);
        editableInputListener(est);
        function editableInputListener(input) {
            input.addEventListener("input", () => {
                input.removeAttribute("aria-invalid");
                if (!errBox.hidden && errTitle.textContent === cgT("enter_amount", "Enter an amount.")) hideError();
            });
        }

        form.addEventListener("htmx:beforeRequest", (e) => {
            if (e.detail.elt !== form) return;
            hideError();
            setBusy(true);
            setResultsVisible(true);
            stage.classList.add("is-loading");
            loadingStatus.textContent = cgT("comparing_ex", "Comparing exchanges…");
            track("Quotes Requested");
            requestAnimationFrame(scrollToResults);
        });

        document.body.addEventListener("htmx:afterSwap", (e) => {
            if (!e.detail.target || e.detail.target.id !== "estimate-container") return;
            stage.classList.remove("is-loading");
            hasResults = true;
            setBusy(false);
            applySortPreference();
            updateComputedFromBest();
            const count = container.querySelectorAll(".quote:not(.is-blocked)").length;
            loadingStatus.textContent = count ? cgT("quotes_loaded", "%s quotes loaded.", count) : cgT("no_quotes_avail", "No quotes available.");
        });

        function readError(xhr) {
            let t = (xhr && xhr.responseText) || "";
            try {
                const j = JSON.parse(t);
                if (typeof j === "string") t = j;
                else if (j && j.message) t = j.message;
            } catch (err) { /* not JSON */ }
            const doc = new DOMParser().parseFromString(t, "text/html");
            return (doc.body.textContent || "").replace(/\s+/g, " ").trim().slice(0, 240);
        }

        function friendlyError(status, raw) {
            const r = raw.toLowerCase();
            if (status === 429) return [cgT("e429", "Too many requests."), cgT("e429_sub", "Wait a few seconds, then try again.")];
            if (status === 403) return [cgT("e403", "Session expired."), cgT("e403_sub", "Reload the page and try again.")];
            if (r.indexOf("fixed-rate") !== -1) return [cgT("efixed", "Fixed rates aren't available right now."), cgT("efixed_sub", "Switch to a floating rate, or try again later.")];
            if (r.indexOf("parsing amount") !== -1) return [cgT("enter_amount", "Enter an amount."), ""];
            if (/\bmin(imum)?\b/.test(r)) return [cgT("emin", "Amount too small."), cgT("emin_sub", "This pair has a minimum amount. Try a larger amount.")];
            if (/\bmax(imum)?\b/.test(r)) return [cgT("emax", "Amount too large."), cgT("emax_sub", "No partner can take this much in one swap. Try a smaller amount, or contact us for large swaps.")];
            if (/no (rates|estimates|quotes|offers|results)|not supported|unsupported/.test(r)) return [cgT("enone", "No quotes for this amount."), cgT("enone_sub", "No partner can quote this pair and amount right now. The amount may be below the minimum. Try a larger amount, or another coin or network.")];
            return [cgT("egeneric", "Couldn't get quotes."), cgT("egeneric_sub", "Something went wrong on our side. Try again in a moment.")];
        }

        function onRequestFailed(title, text) {
            stage.classList.remove("is-loading");
            setBusy(false);
            computedInput().value = "";
            // Never leave quotes for a different pair or amount on screen.
            container.innerHTML = "";
            hasResults = false;
            setResultsVisible(false);
            showError(title, text);
            track("Quotes Error");
        }

        form.addEventListener("htmx:responseError", (e) => {
            const raw = readError(e.detail.xhr);
            const msg = friendlyError(e.detail.xhr.status, raw);
            onRequestFailed(msg[0], msg[1]);
        });

        form.addEventListener("htmx:sendError", () => {
            onRequestFailed(cgT("eoffline", "You appear to be offline."), cgT("eoffline_sub", "Check your connection and try again."));
        });

        form.addEventListener("htmx:timeout", () => {
            onRequestFailed(cgT("eslow", "Exchanges are slow to respond."), cgT("eslow_sub", "Try again in a moment."));
        });

        // ── Quote list: sorting lives in cg.js; this keeps the estimate field ──
        function applySortPreference() {
            const root = container.querySelector(".quotes");
            if (root && window.cgQuotes) window.cgQuotes.applyPreference(root);
        }

        container.addEventListener("click", (e) => {
            if (e.target.closest(".quote button[type=submit], .route-card a.cg-btn")) {
                track("Quote Selected");
            }
        });

        function updateComputedFromBest() {
            const best = container.querySelector('.quote[data-best="true"]');
            // Floating-rate payouts are estimates: mark them like the quote list.
            const mark = currentMode !== "pay" && !fixedRate() ? "~" : "";
            computedInput().value = best ? mark + best.dataset.display : "";
        }

        // ── Coin picker ──────────────────────────────────────────
        const popular = picker.querySelector(".coin-picker__popular");
        const chips = Array.from(picker.querySelectorAll(".coin-chip"));
        let activeIndex = -1;

        function visibleOptions() {
            return options.filter((o) => !o.hidden);
        }

        function setActive(i) {
            const vis = visibleOptions();
            options.forEach((o) => o.classList.remove("is-active"));
            activeIndex = vis.length ? Math.max(0, Math.min(i, vis.length - 1)) : -1;
            if (activeIndex >= 0) vis[activeIndex].classList.add("is-active");
        }

        function filterCoins(q) {
            const terms = q.toLowerCase().trim().split(/\s+/).filter(Boolean);
            let shown = 0;
            options.forEach((o) => {
                const hay = o.dataset.search;
                const match = terms.every((t) => hay.indexOf(t) !== -1);
                o.hidden = !match;
                if (match) shown++;
            });
            emptyMsg.hidden = shown > 0;
            popular.hidden = terms.length > 0;
            if (terms.length) {
                setActive(0);
            } else {
                // No query: don't fake a highlight; Enter/↓ starts from the current coin.
                options.forEach((o) => o.classList.remove("is-active"));
                activeIndex = Math.max(0, visibleOptions().findIndex((o) => o.hasAttribute("aria-current")));
            }
        }

        function markCurrent() {
            const c = coins[pickerSide];
            const is = (el) => c && el.dataset.ticker === c.ticker && el.dataset.network === c.network;
            options.forEach((o) => {
                if (is(o)) o.setAttribute("aria-current", "true");
                else o.removeAttribute("aria-current");
            });
            chips.forEach((ch) => {
                if (is(ch)) ch.setAttribute("aria-current", "true");
                else ch.removeAttribute("aria-current");
            });
        }

        function openPicker(side) {
            pickerSide = side;
            $("coin-picker-title").textContent = side === "send" ? cgT("pick_send", "Select coin to send") : cgT("pick_receive", "Select coin to receive");
            search.value = "";
            markCurrent();
            filterCoins("");
            picker.classList.remove("is-closing");
            picker.style.transform = "";
            picker.showModal();
            const current = list.querySelector('.coin-option[aria-current="true"]');
            if (current) current.scrollIntoView({ block: "center" });
            // Don't pop the on-screen keyboard over the sheet on touch devices.
            if (!coarse.matches) search.focus();
            else picker.querySelector("[data-close]").focus({ preventScroll: true });
            track("Coin Picker Open");
        }

        function closePicker() {
            if (!picker.open || picker.classList.contains("is-closing")) return;
            if (reduceMotion.matches) {
                picker.close();
                return;
            }
            picker.classList.add("is-closing");
            const done = () => {
                picker.classList.remove("is-closing");
                picker.style.transform = "";
                picker.style.transition = "";
                picker.close();
            };
            picker.addEventListener("animationend", done, { once: true });
            setTimeout(() => { if (picker.open) done(); }, 400);
        }

        function selectCoin(el) {
            const opt = el.classList.contains("coin-option") ? el : findOption(el.dataset.ticker, el.dataset.network);
            if (!opt) return;
            const picked = coinFromOption(opt);
            const other = pickerSide === "send" ? "receive" : "send";
            const o = coins[other];
            if (o && o.ticker === picked.ticker && o.network === picked.network) {
                // Picking the other side's coin swaps the pair.
                coins[other] = coins[pickerSide];
                renderCoin(other);
            }
            coins[pickerSide] = picked;
            renderCoin(pickerSide);
            computedInput().value = "";
            hideError();
            closePicker();
            refetchIfShowing();
        }

        ["send", "receive"].forEach((side) => {
            $("coin-trigger-" + side).addEventListener("click", () => openPicker(side));
        });

        picker.addEventListener("click", (e) => {
            if (e.target.closest("[data-close]")) {
                closePicker();
                return;
            }
            const choice = e.target.closest(".coin-option, .coin-chip");
            if (choice) {
                selectCoin(choice);
                return;
            }
            // Click on the backdrop (outside the dialog box).
            if (e.target === picker) {
                const r = picker.getBoundingClientRect();
                const inside = e.clientX >= r.left && e.clientX <= r.right && e.clientY >= r.top && e.clientY <= r.bottom;
                if (!inside) closePicker();
            }
        });

        picker.addEventListener("cancel", (e) => {
            e.preventDefault();
            closePicker();
        });

        search.addEventListener("input", () => filterCoins(search.value));

        search.addEventListener("keydown", (e) => {
            const vis = visibleOptions();
            if (e.key === "ArrowDown") {
                e.preventDefault();
                if (vis.length) vis[Math.max(activeIndex, 0)].focus();
            } else if (e.key === "Enter") {
                e.preventDefault();
                if (activeIndex >= 0 && vis[activeIndex]) selectCoin(vis[activeIndex]);
            }
        });

        list.addEventListener("keydown", (e) => {
            if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
            const vis = visibleOptions();
            const i = vis.indexOf(document.activeElement);
            if (i === -1) return;
            e.preventDefault();
            if (e.key === "ArrowUp" && i === 0) {
                search.focus();
                return;
            }
            const next = vis[Math.max(0, Math.min(vis.length - 1, i + (e.key === "ArrowDown" ? 1 : -1)))];
            next.focus();
            setActive(vis.indexOf(next));
        });

        // ── Bottom sheet: drag down to dismiss (phones) ─────────
        // Tracks the finger 1:1, projects momentum on release, and either
        // settles back or continues off-screen at the release velocity.
        const sheetMQ = window.matchMedia("(max-width: 640px)");
        const handles = [picker.querySelector(".coin-picker__grip"), picker.querySelector(".coin-picker__head")];
        let drag = null;

        function project(velocityPxPerSec, decel) {
            const d = decel || 0.99;
            return (velocityPxPerSec / 1000) * d / (1 - d);
        }

        handles.forEach((h) => {
            h.addEventListener("pointerdown", (e) => {
                if (!sheetMQ.matches || e.target.closest("button")) return;
                h.setPointerCapture(e.pointerId);
                drag = { startY: e.clientY, dy: 0, samples: [{ y: e.clientY, t: e.timeStamp }] };
                picker.classList.add("is-dragging");
                picker.style.transition = "none";
            });
            h.addEventListener("pointermove", (e) => {
                if (!drag) return;
                let dy = e.clientY - drag.startY;
                if (dy < 0) dy = -Math.pow(-dy, 0.7); // resist upward drag
                drag.dy = dy;
                drag.samples.push({ y: e.clientY, t: e.timeStamp });
                if (drag.samples.length > 5) drag.samples.shift();
                picker.style.transform = "translateY(" + dy + "px)";
            });
            const end = () => {
                if (!drag) return;
                const s = drag.samples;
                const first = s[0];
                const last = s[s.length - 1];
                const dt = Math.max(1, last.t - first.t);
                const v = ((last.y - first.y) / dt) * 1000; // px/s
                const projected = drag.dy + project(v);
                const height = picker.getBoundingClientRect().height;
                picker.classList.remove("is-dragging");
                drag = null;
                if (projected > height * 0.35) {
                    const remaining = Math.max(1, height - Math.max(0, parseFloat(picker.style.transform.replace(/[^\d.-]/g, "")) || 0));
                    const ms = Math.max(120, Math.min(320, remaining / Math.max(Math.abs(v), 600) * 1000));
                    picker.style.transition = "transform " + ms + "ms cubic-bezier(0.25, 1, 0.5, 1)";
                    picker.style.transform = "translateY(100%)";
                    setTimeout(() => {
                        picker.close();
                        picker.style.transform = "";
                        picker.style.transition = "";
                    }, ms);
                } else {
                    picker.style.transition = "transform 320ms cubic-bezier(0.25, 1, 0.5, 1)";
                    picker.style.transform = "";
                    setTimeout(() => { picker.style.transition = ""; }, 320);
                }
            };
            h.addEventListener("pointerup", end);
            h.addEventListener("pointercancel", end);
        });

        // Start state: show the computed placeholder correctly.
        setBusy(false);
    }

    if (document.readyState === "loading") {
        document.addEventListener("DOMContentLoaded", init);
    } else {
        init();
    }
})();
