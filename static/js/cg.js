// CypherGoat site-wide behaviour: copy buttons, tap-to-open tips, nav state.
// Progressive enhancement only: every page works without this file.
(function () {
    "use strict";

    document.documentElement.classList.add("js-enabled");

    // Translated strings, rendered by the server into <script id="cg-i18n">.
    // cgT("key", "English fallback", arg...) replaces %s in order.
    let strings = {};
    try {
        const el = document.getElementById("cg-i18n");
        if (el) strings = JSON.parse(el.textContent) || {};
    } catch (e) { strings = {}; }
    window.cgT = function (key, fallback) {
        let out = Object.prototype.hasOwnProperty.call(strings, key) ? strings[key] : fallback;
        for (let i = 2; i < arguments.length; i++) { const v = String(arguments[i]); out = out.replace("%s", function () { return v; }); }
        return out;
    };

    function ready(fn) {
        if (document.readyState === "loading") {
            document.addEventListener("DOMContentLoaded", fn);
        } else {
            fn();
        }
    }

    // ── Copy buttons ─────────────────────────────────────────
    // <button class="cg-copy" data-copy="value"> or data-copy-target="#id"
    function fallbackCopy(text) {
        const ta = document.createElement("textarea");
        ta.value = text;
        ta.setAttribute("readonly", "");
        ta.style.position = "fixed";
        ta.style.opacity = "0";
        document.body.appendChild(ta);
        ta.select();
        let ok = false;
        try { ok = document.execCommand("copy"); } catch (e) { ok = false; }
        document.body.removeChild(ta);
        return ok;
    }

    function copyText(text) {
        if (navigator.clipboard && window.isSecureContext) {
            return navigator.clipboard.writeText(text).then(function () { return true; }, function () { return fallbackCopy(text); });
        }
        return Promise.resolve(fallbackCopy(text));
    }

    document.addEventListener("click", function (e) {
        const btn = e.target.closest(".cg-copy");
        if (!btn) return;
        e.preventDefault();
        let text = btn.getAttribute("data-copy");
        const target = btn.getAttribute("data-copy-target");
        if (!text && target) {
            const el = document.querySelector(target);
            text = el ? (el.value || el.textContent || "").trim() : "";
        }
        if (!text) return;
        const label = btn.querySelector(".cg-copy__label") || btn;
        const original = btn.getAttribute("data-label") || label.textContent;
        btn.setAttribute("data-label", original);
        copyText(text).then(function (ok) {
            btn.setAttribute("data-copied", ok ? "true" : "false");
            label.textContent = ok ? cgT("copied", "Copied") : cgT("select_copy", "Select & copy");
            const live = document.getElementById("cg-live");
            if (live) live.textContent = ok ? cgT("copied_live", "Copied to clipboard") : cgT("copy_failed", "Copy failed, select the text manually");
            clearTimeout(btn._cgTimer);
            btn._cgTimer = setTimeout(function () {
                btn.removeAttribute("data-copied");
                label.textContent = original;
            }, 1600);
        });
    });

    // ── Tap-to-open tips (.cg-tip) ───────────────────────────
    document.addEventListener("click", function (e) {
        const tip = e.target.closest(".cg-tip");
        document.querySelectorAll(".cg-tip.is-open").forEach(function (open) {
            if (open !== tip) {
                open.classList.remove("is-open");
                open.setAttribute("aria-expanded", "false");
            }
        });
        if (!tip || e.target.closest(".cg-tip__body a")) return;
        const open = tip.classList.toggle("is-open");
        tip.setAttribute("aria-expanded", open ? "true" : "false");
    });

    document.addEventListener("keydown", function (e) {
        if (e.key === "Escape") {
            document.querySelectorAll(".cg-tip.is-open").forEach(function (open) {
                open.classList.remove("is-open");
                open.setAttribute("aria-expanded", "false");
            });
        }
        // Space/Enter on a focusable tip toggles it like a button.
        const tip = e.target.closest && e.target.closest(".cg-tip");
        if (tip && e.target === tip && (e.key === "Enter" || e.key === " ")) {
            e.preventDefault();
            tip.click();
        }
    });

    // ── Quote list sorting (.quotes from /estimate) ──────────
    function getSortPref() {
        try { return sessionStorage.getItem("sortPreference") || "rate"; } catch (e) { return "rate"; }
    }

    function setSortPref(v) {
        try { sessionStorage.setItem("sortPreference", v); } catch (e) { /* private mode */ }
    }

    function sortQuotes(root, by) {
        const listEl = root.querySelector(".quote-list");
        if (!listEl) return;
        const mode = listEl.dataset.mode === "pay" ? "pay" : "swap";
        const quotes = Array.from(listEl.querySelectorAll(":scope > .quote"));
        quotes.sort(function (a, b) {
            const av = parseFloat(a.dataset.value);
            const bv = parseFloat(b.dataset.value);
            const byRate = mode === "pay" ? av - bv : bv - av;
            if (by === "kyc") {
                const k = parseInt(a.dataset.kyc, 10) - parseInt(b.dataset.kyc, 10);
                return k !== 0 ? k : byRate;
            }
            return byRate;
        });
        quotes.forEach(function (q) { listEl.appendChild(q); });
        root.querySelectorAll(".quote-sort button").forEach(function (b) {
            b.setAttribute("aria-pressed", b.dataset.sort === by ? "true" : "false");
        });
        root.querySelectorAll(".route-card[data-sort]").forEach(function (c) {
            c.hidden = c.dataset.sort !== by;
        });
    }

    window.cgQuotes = {
        sort: sortQuotes,
        applyPreference: function (root) { sortQuotes(root, getSortPref()); },
    };

    document.addEventListener("click", function (e) {
        const b = e.target.closest(".quote-sort button");
        if (!b) return;
        const root = b.closest(".quotes");
        if (!root) return;
        setSortPref(b.dataset.sort);
        sortQuotes(root, b.dataset.sort);
    });

    document.addEventListener("htmx:afterSwap", function (e) {
        const t = e.detail && e.detail.target;
        const root = t && t.querySelector && t.querySelector(".quotes");
        if (root) sortQuotes(root, getSortPref());
    });

    ready(function () {
        document.body.classList.add("js-enabled");

        // Mark the current nav item.
        const path = window.location.pathname.replace(/^\/(sv|el|ru)(?=\/|$)/, "").replace(/\/+$/, "") || "/";
        document.querySelectorAll(".site-header a[data-nav]").forEach(function (a) {
            const match = a.getAttribute("data-nav");
            if (match === path || (match !== "/" && path.indexOf(match) === 0)) {
                a.setAttribute("aria-current", "page");
            }
        });

        // Close the Learn menu on outside click / Escape.
        const menus = document.querySelectorAll(".nav-menu-group");
        document.addEventListener("click", function (e) {
            menus.forEach(function (d) {
                if (d.open && !d.contains(e.target)) d.open = false;
            });
        });
        document.addEventListener("keydown", function (e) {
            if (e.key === "Escape") menus.forEach(function (d) { d.open = false; });
        });
    });
})();
