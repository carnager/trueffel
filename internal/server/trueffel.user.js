// ==UserScript==
// @name         trüffel: Last.fm library
// @namespace    trueffel
// @version      1.0
// @description  Sends the artists of your Last.fm library pages to trüffel while you look at them.
// @match        https://www.last.fm/user/*/library/artists*
// @match        https://www.last.fm/*/user/*/library/artists*
// @grant        GM_xmlhttpRequest
// @grant        GM.xmlHttpRequest
// @connect      __HOST__
// @noframes
// ==/UserScript==
'use strict';
(() => {
  const ORIGIN = '__ORIGIN__';
  const send = typeof GM_xmlhttpRequest === 'function' ? GM_xmlhttpRequest : o => GM.xmlHttpRequest(o);
  const box = document.createElement('div');
  box.style.cssText = 'position:fixed;right:16px;bottom:16px;z-index:99999;padding:8px 14px;border-left:3px solid #d97a3d;border-radius:3px;background:#131312;color:#d9d6cf;font:14px system-ui,sans-serif';
  const say = t => { box.textContent = 'trüffel: ' + t; if (!box.isConnected) document.body.append(box); };
  let done = '';

  function read() {
    const m = /^(?:\/[a-z]{2})?\/user\/([^/]+)\/library\/artists\/?$/.exec(location.pathname);
    if (!m) { box.remove(); done = ''; return; }
    const rows = [...document.querySelectorAll('.chartlist-row')].map(r => ({
      name: (r.querySelector('.chartlist-name a') || {}).textContent?.trim() || '',
      plays: +((r.querySelector('.chartlist-count-bar-value') || {}).textContent || '').replace(/\D/g, ''),
    })).filter(a => a.name && a.plays > 0);
    // Last.fm changes pages without loading them anew
    const seen = location.href + JSON.stringify(rows);
    if (seen === done) return;
    done = seen;
    const q = new URLSearchParams(location.search);
    const preset = q.get('date_preset');
    if (q.has('from') || q.has('to') || q.has('rangetype') || preset && preset !== 'ALL') { say('only the list of all time is read'); return; }
    if (!rows.length) { say('no artists found on this page'); return; }
    say('sending ' + rows.length + ' artists');
    send({
      method: 'POST', url: ORIGIN + '/api/history/lastfm', timeout: 10000,
      headers: { 'Content-Type': 'application/json', 'X-Trueffel': '1' },
      data: JSON.stringify({ user: decodeURIComponent(m[1]), artists: rows }),
      onload: r => {
        let v = {};
        try { v = JSON.parse(r.responseText); } catch { /* reported below */ }
        say(r.status === 200 ? `${rows.length} artists read, ${v.total} in all. Open the next page for more.` : v.error || 'error ' + r.status);
      },
      onerror: () => { say('is not running at ' + ORIGIN); },
      ontimeout: () => { say('does not answer at ' + ORIGIN); },
    });
  }
  setInterval(read, 1000);
  read();
})();
