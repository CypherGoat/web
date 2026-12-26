---
title: "CypherGoat vs. Scrapers: Why We Still Refuse to Use Cloudflare"
description: "How we built Gate to fight rate scraping while keeping CypherGoat accessible over Tor, I2P and VPNs, with or without JavaScript."
date: 2026-12-13
draft: false
author: "4rkal"
---

Earlier this year we wrote about how you can [use CypherGoat with JavaScript disabled](/blog/js-optional).

It would be a bit ridiculous if the first thing you saw when you opened CypherGoat in Tor Browser was a page asking you to enable JavaScript.

So when we built **Gate**, our own anti-bot system written in Go, the first thing on our list was to make sure we didn't get in your way.

**We don't block you for using Tor, I2P or a VPN, or for having JavaScript disabled.** You can open our onion service in Tor Browser, compare rates and complete a swap with JavaScript off. Even if you get a challenge along the way, you can leave it off.

## What happened in the first two days?

Within 48 hours of going live, Gate had blocked, challenged or rate limited **over 70% of the requests it checked** for pages and exchange rates.

That figure looks fairly alarming if you're wondering what your chances are of getting through to CypherGoat.

The important word here is *requests*. A single scraper can request the same BTC to XMR quote thousands of times. Block every one of those requests and the percentage goes up considerably, even if everyone who came to swap got through just fine.

Here's roughly how those requests broke down.

| What Gate did | Share of requests checked |
|---|---:|
| Passed through | 28% |
| Blocked | 45% |
| Challenged | 19% |
| Rate limited | 8% |

Around **1% of challenges** were solved. Some were completed with JavaScript disabled. We can't tell from those figures alone how many people ran into trouble, which is why we spent quite a bit of time testing the ways people actually use CypherGoat.

## What if someone on your VPN is scraping us?

Let's say you connect to a popular VPN server and open CypherGoat for the first time. Someone else on that server has spent the entire morning scraping our rates.

As far as our website is concerned, you both have the same IP address.

If we simply banned that IP, you'd be blocked before you even had a chance to select XMR. The scraper, meanwhile, could just switch servers.

One of our automated tests simulates **dozens of browsers sharing an IP address**, all opening pages and requesting rates. If a single one of them gets challenged or blocked during that test, it fails.

We've taken similar care with our onion service. Gate can tell separate Tor circuits apart, so we can deal with a scraper on one circuit without treating everyone visiting our onion address as the same person.

## Why don't we just use Cloudflare?

It would certainly save us quite a bit of work. [OrangeFren](https://hypestat.com/info/orangefren.com), [Swapzone](https://hypestat.com/info/swapzone.io), [SwapSpace](https://hypestat.com/info/swapspace.co) and [Intercambio](https://www.ipaddress.com/website/intercambio.app/) all use Cloudflare currently.

For us, the deciding factor was what happens when you paste any address into the swap form.

As [Cloudflare explains in its documentation](https://developers.cloudflare.com/ssl/origin-configuration/ssl-modes/), with its standard HTTPS proxy your browser establishes an encrypted connection to Cloudflare. Cloudflare then opens a separate connection to the website's server.

If we put CypherGoat behind that proxy, Cloudflare would be in a position to read the address you just pasted and the amount you're exchanging.

We'd rather keep one less company involved in your swap.

You still have to trust CypherGoat and the exchange you select. That exchange may also use Cloudflare on its end. What we can control is what happens between your browser and CypherGoat.

## What does Gate itself see?

Gate handles requests to CypherGoat, so we also had to decide what information it should keep.

For example, when Gate logs a decision about a transaction page, the entire path in that log is `/transaction/*`. The transaction ID and query parameters are left out. Gate also uses a keyed hash in place of your IP address to keep track of request counts.

The challenge page is self-contained. There are no third-party CAPTCHAs or browser fingerprinting scripts. If you use a text browser, there's even a **Continue** button.

## If we get it wrong

We've been extremely careful to avoid blocking legitimate users. We can still get it wrong.

If you get stuck in a challenge loop or find yourself blocked while using [CypherGoat](https://cyphergoat.com), please let us know which browser you were using, whether JavaScript was enabled and how you connected to the site.

If the only way you can get a quote is to turn off Tor or enable JavaScript, that's something we need to fix on our end.
