<style>
#tab-explore.explore-page {
    width: 100%;
    margin: 0;
    padding: 0;
    background: transparent !important;
    border: none !important;
    border-radius: 0 !important;
}
#tab-explore .explore-header {
    padding: 0 !important;
    margin: 0 !important;
    border: none !important;
    border-radius: 0 !important;
    background: transparent !important;
}
#tab-explore .explore-title {
    margin: 0 !important;
    padding: 16px 16px 14px !important;
    font-size: 16px !important;
    font-weight: 700 !important;
    text-align: center !important;
    color: var(--text-color, #fff) !important;
}
#tab-explore .explore-search-form {
    display: flex !important;
    flex-direction: row !important;
    align-items: center !important;
    gap: 10px !important;
    margin: 0 16px 10px !important;
    padding: 9px 14px !important;
    border-radius: 8px !important;
    border: 1px solid var(--border-strong) !important;
    background: var(--input-bg) !important;
}
#tab-explore .explore-search-form .material-icons-outlined {
    font-size: 20px !important;
    color: var(--text-muted, #9ca3af) !important;
    flex-shrink: 0 !important;
    margin: 0 !important;
}
#tab-explore .explore-search-form input {
    flex: 1 1 auto !important;
    width: 100% !important;
    min-width: 0 !important;
    background: transparent !important;
    border: none !important;
    outline: none !important;
    box-shadow: none !important;
    color: var(--text-color, #fff) !important;
    font-size: 14px !important;
    padding: 0 !important;
    margin: 0 !important;
}
#tab-explore .explore-tabs {
    display: grid !important;
    grid-template-columns: repeat(4, 1fr) !important;
    gap: 0 !important;
    border-bottom: 1px solid var(--border-color) !important;
    padding: 0 8px !important;
}
#tab-explore .explore-tab-btn {
    position: relative !important;
    width: 100% !important;
    background: transparent !important;
    background-image: none !important;
    box-shadow: none !important;
    border: none !important;
    border-radius: 0 !important;
    color: var(--text-muted, #9ca3af) !important;
    padding: 12px 6px !important;
    margin: 0 !important;
    font-size: 13.5px !important;
    font-weight: 600 !important;
    cursor: pointer !important;
    text-align: center !important;
    transition: color 0.15s ease !important;
}
#tab-explore .explore-tab-btn:hover {
    color: var(--text-color, #fff) !important;
    background: transparent !important;
}
#tab-explore .explore-tab-btn.active {
    color: var(--text-color, #fff) !important;
}
#tab-explore .explore-tab-btn.active::after {
    content: "";
    position: absolute;
    left: 25%;
    right: 25%;
    bottom: 0;
    height: 3px;
    border-radius: 3px 3px 0 0;
    background: var(--primary);
}
#tab-explore .explore-content {
    padding: 0 !important;
}
#tab-explore .explore-content .toot-card {
    border-radius: 0 !important;
    border-left: none !important;
    border-right: none !important;
    border-top: none !important;
    margin-bottom: 0 !important;
}
#tab-explore .explore-tag-row {
    display: flex !important;
    align-items: center !important;
    justify-content: space-between !important;
    gap: 12px !important;
    padding: 14px 16px !important;
    border-bottom: 1px solid var(--border-color) !important;
    text-decoration: none !important;
    color: var(--text-color, #fff) !important;
    background: transparent !important;
}
#tab-explore .explore-tag-row:hover {
    background: var(--surface-hover) !important;
}
#tab-explore .explore-news-hero {
    display: block !important;
    text-decoration: none !important;
    color: var(--text-color, #fff) !important;
    border: 1px solid var(--border-color) !important;
    border-radius: 14px !important;
    overflow: hidden !important;
    margin-bottom: 12px !important;
    background: var(--surface-subtle) !important;
}
#tab-explore .explore-news-hero img {
    width: 100% !important;
    max-height: 280px !important;
    object-fit: cover !important;
    display: block !important;
}
#tab-explore .explore-news-row {
    display: flex !important;
    align-items: center !important;
    justify-content: space-between !important;
    gap: 14px !important;
    padding: 14px 16px !important;
    border-bottom: 1px solid var(--border-color) !important;
    text-decoration: none !important;
    color: var(--text-color, #fff) !important;
    background: transparent !important;
}
#tab-explore .explore-news-row:hover {
    background: var(--surface-hover) !important;
}
#tab-explore .explore-news-thumb {
    width: 84px !important;
    height: 84px !important;
    border-radius: 10px !important;
    object-fit: cover !important;
    flex-shrink: 0 !important;
}
#tab-explore .explore-posts-badge {
    display: inline-block !important;
    font-size: 11.5px !important;
    font-weight: 600 !important;
    padding: 3px 8px !important;
    border-radius: 6px !important;
    background: var(--surface-active) !important;
    color: var(--text-muted, #9ca3af) !important;
}
</style>
<div id="tab-explore" class="explore-page">
    <div class="explore-header">
        <h2 class="explore-title"><?= __('nav_explore', 'Explore') ?></h2>
        <form class="explore-search-form" onsubmit="event.preventDefault(); window.submitExploreSearch();">
            <span class="material-icons-outlined">search</span>
            <input type="text" id="explore-search-input" placeholder="<?= __('explore_search_placeholder', 'Search or paste link...') ?>" autocomplete="off">
        </form>
        <div class="explore-tabs" role="tablist">
            <button type="button" class="explore-tab-btn active" data-explore-tab="posts" onclick="window.switchExploreTab('posts')"><?= __('explore_posts', 'Posts') ?></button>
            <button type="button" class="explore-tab-btn" data-explore-tab="hashtags" onclick="window.switchExploreTab('hashtags')"><?= __('explore_hashtags', 'Hashtags') ?></button>
            <button type="button" class="explore-tab-btn" data-explore-tab="people" onclick="window.switchExploreTab('people')"><?= __('explore_people', 'People') ?></button>
            <button type="button" class="explore-tab-btn" data-explore-tab="news" onclick="window.switchExploreTab('news')"><?= __('explore_news', 'News') ?></button>
        </div>
        <div id="explore-lang-bar" style="display:flex;align-items:center;gap:6px;flex-wrap:wrap;padding:10px 16px;border-bottom:1px solid var(--border-color);font-size:12px;"></div>
    </div>
    <div id="explore-content-container" class="explore-content">
        <div style="text-align:center; padding: 30px; color: var(--text-muted);"><?= __('loading', 'Loading...') ?></div>
    </div>
</div>
<script>
(function () {
    function esc(s) {
        if (typeof escapeHTML === 'function') return escapeHTML(s);
        return String(s || '').replace(/[&<>"']/g, function (c) {
            return ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c];
        });
    }
    function pUrl(u) {
        if (typeof proxyUrl === 'function') return proxyUrl(u);
        return u || '';
    }
    function sparkline(history) {
        if (!Array.isArray(history) || history.length === 0) return '';
        var pts = history.slice(0, 7).reverse().map(function (h) { return parseInt(h.uses || '0', 10); });
        var max = Math.max.apply(null, [1].concat(pts));
        var w = 72, h = 26, step = pts.length > 1 ? w / (pts.length - 1) : w;
        var coords = pts.map(function (v, i) {
            return (i * step).toFixed(1) + ',' + (h - 3 - (v / max) * (h - 6)).toFixed(1);
        }).join(' ');
        return '<svg width="' + w + '" height="' + h + '" viewBox="0 0 ' + w + ' ' + h + '" style="flex-shrink:0;"><polyline fill="none" stroke="var(--primary)" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" points="' + coords + '"/></svg>';
    }

    window.submitExploreSearch = function () {
        var q = (document.getElementById('explore-search-input')?.value || '').trim();
        if (!q) return;
        var base = window.KUTSOCIAL_BASE_PATH || '';
        window.location.href = base + '/search-results?q=' + encodeURIComponent(q);
    };

    var exploreState = { offset: 0, loading: false, hasMore: true, observer: null };

    function getSavedLangs() {
        var saved = ['es', 'en'];
        try {
            var raw = localStorage.getItem('kutsocial_explore_languages');
            if (raw) {
                var parsed = JSON.parse(raw);
                if (Array.isArray(parsed) && parsed.length > 0) saved = parsed;
            }
        } catch (e) {}
        return saved;
    }

    function renderLangBar() {
        var bar = document.getElementById('explore-lang-bar');
        if (!bar) return;
        var active = getSavedLangs();
        var options = [
            { code: 'es', flag: '🇪🇸', title: 'Español' },
            { code: 'en', flag: '🇺🇸', title: 'English' },
            { code: 'fr', flag: '🇫🇷', title: 'Français' },
            { code: 'pt', flag: '🇵🇹', title: 'Português' },
            { code: 'de', flag: '🇩🇪', title: 'Deutsch' },
            { code: 'all', flag: '🌐', title: '<?= addslashes(__('all', 'Todos')) ?>' }
        ];
        bar.innerHTML = '<span style="color:var(--text-muted);margin-right:4px;font-size:12px;"><?= addslashes(__('language', 'Idioma')) ?>:</span>' + options.map(function (o) {
            var isOn = active.indexOf(o.code) !== -1;
            var bg = isOn ? 'var(--primary)' : 'var(--surface-hover, rgba(255,255,255,0.06))';
            var bd = isOn ? 'var(--primary)' : 'var(--border-color)';
            return '<button type="button" data-exp-lang="' + o.code + '" title="' + o.title + '" aria-label="' + o.title + '" style="width:auto !important;min-width:0;margin:0 !important;flex:0 0 auto;display:inline-flex;align-items:center;justify-content:center;border:1px solid ' + bd + ';border-radius:999px;padding:4px 10px;font-size:15px;line-height:1.2;cursor:pointer;background:' + bg + ';box-shadow:none !important;transition:transform 0.12s ease;">' + o.flag + '</button>';
        }).join('');
        bar.querySelectorAll('[data-exp-lang]').forEach(function (btn) {
            btn.addEventListener('click', function () {
                var code = btn.getAttribute('data-exp-lang');
                var next;
                if (code === 'all') {
                    next = ['all'];
                } else {
                    var cur = getSavedLangs().filter(function (c) { return c !== 'all'; });
                    var idx = cur.indexOf(code);
                    if (idx !== -1) cur.splice(idx, 1); else cur.push(code);
                    next = cur.length > 0 ? cur : [code];
                }
                localStorage.setItem('kutsocial_explore_languages', JSON.stringify(next));
                renderLangBar();
                window.switchExploreTab('posts');
            });
        });
    }

    async function loadExplorePosts(append, headers, container) {
        if (exploreState.loading) return;
        exploreState.loading = true;
        if (!append) {
            exploreState.offset = 0;
            exploreState.hasMore = true;
            if (exploreState.observer) { exploreState.observer.disconnect(); exploreState.observer = null; }
        }
        var oldBtn = document.getElementById('explore-load-more-wrap');
        if (oldBtn) oldBtn.remove();

        var savedLangs = getSavedLangs();
        var res = await fetch('/api/v1/trends/statuses?limit=20&offset=' + exploreState.offset + '&langs=' + encodeURIComponent(savedLangs.join(',')), { headers: headers });
        var items = await res.json();
        if (!append) container.innerHTML = '';

        if (!Array.isArray(items) || items.length === 0) {
            exploreState.hasMore = false;
            exploreState.loading = false;
            if (!append) {
                container.innerHTML = '<div style="text-align:center; padding: 30px; color: var(--text-muted);"><?= addslashes(__('explore_no_posts', 'No trending posts yet.')) ?></div>';
            }
            return;
        }

        items.forEach(function (st) {
            if (typeof createThreadTootElement === 'function') {
                container.appendChild(createThreadTootElement(st, false));
            } else {
                var div = document.createElement('div');
                div.className = 'toot-card';
                div.style.cssText = 'padding:16px 20px; border-bottom:1px solid var(--border-color);';
                div.innerHTML = '<div style="font-weight:700; margin-bottom:6px;">' + esc(st.account?.display_name || st.account?.username) + ' <span style="font-weight:400; color:var(--text-muted); font-size:12.5px;">@' + esc(st.account?.acct || st.account?.username || '') + '</span></div><div class="toot-content">' + (st.content || '') + '</div>';
                container.appendChild(div);
            }
        });

        exploreState.offset += items.length;
        exploreState.hasMore = items.length >= 20;
        exploreState.loading = false;

        if (exploreState.hasMore) {
            var wrap = document.createElement('div');
            wrap.id = 'explore-load-more-wrap';
            wrap.style.cssText = 'text-align:center; padding:18px;';
            var btn = document.createElement('button');
            btn.type = 'button';
            btn.className = 'btn-secondary';
            btn.textContent = '<?= addslashes(__('load_more', 'Cargar más')) ?>';
            btn.style.cssText = 'width:auto !important;margin:0 auto !important;padding:8px 22px;border-radius:999px;cursor:pointer;';
            btn.onclick = function () { loadExplorePosts(true, headers, container); };
            wrap.appendChild(btn);
            container.appendChild(wrap);

            if ('IntersectionObserver' in window) {
                if (exploreState.observer) exploreState.observer.disconnect();
                exploreState.observer = new IntersectionObserver(function (entries) {
                    if (entries[0] && entries[0].isIntersecting && exploreState.hasMore && !exploreState.loading) {
                        loadExplorePosts(true, headers, container);
                    }
                }, { rootMargin: '200px' });
                exploreState.observer.observe(wrap);
            }
        }
    }

    renderLangBar();

    window.switchExploreTab = async function (tab) {
        document.querySelectorAll('#tab-explore .explore-tab-btn').forEach(function (b) {
            b.classList.toggle('active', b.dataset.exploreTab === tab);
        });
        var langBar = document.getElementById('explore-lang-bar');
        if (langBar) langBar.style.display = (tab === 'posts') ? 'flex' : 'none';
        var container = document.getElementById('explore-content-container');
        if (!container) return;
        container.innerHTML = '<div style="text-align:center; padding: 30px; color: var(--text-muted);"><?= __('loading', 'Loading...') ?></div>';
        var tok = (typeof token !== 'undefined' && token) ? token : (localStorage.getItem('kutsocial_token') || window.KUTSOCIAL_AUTO_TOKEN || '');
        var headers = tok ? { 'Authorization': 'Bearer ' + tok } : {};
        var base = window.KUTSOCIAL_BASE_PATH || '';

        try {
            if (tab === 'posts') {
                await loadExplorePosts(false, headers, container);
            } else if (tab === 'hashtags') {
                var resT = await fetch('/api/v1/trends/tags?limit=20', { headers: headers });
                var tags = await resT.json();
                if (!Array.isArray(tags) || tags.length === 0) {
                    container.innerHTML = '<div style="text-align:center; padding: 30px; color: var(--text-muted);"><?= addslashes(__('explore_no_hashtags', 'No trending hashtags yet.')) ?></div>';
                    return;
                }
                container.innerHTML = tags.map(function (t) {
                    var people = t.total_accounts || (t.history && t.history[0] ? t.history[0].accounts : 0);
                    return '<a class="explore-tag-row" href="' + base + '/tag_' + encodeURIComponent(t.name) + '">' +
                        '<div><div style="font-weight:700; font-size:15px;">#' + esc(t.name) + '</div>' +
                        '<div style="font-size:12.5px; color:var(--text-muted);">' + people + ' <?= addslashes(__('explore_people_recently', 'people recently')) ?></div></div>' +
                        sparkline(t.history) + '</a>';
                }).join('');
            } else if (tab === 'people') {
                var resP = await fetch('/api/v1/directory?limit=24', { headers: headers });
                var users = await resP.json();
                if (!Array.isArray(users) || users.length === 0) {
                    container.innerHTML = '<div style="text-align:center; padding: 30px; color: var(--text-muted);"><?= addslashes(__('explore_no_people', 'No profiles available.')) ?></div>';
                    return;
                }
                container.innerHTML = '<div style="padding:12px 16px; display:flex; flex-direction:column; gap:10px;">' + users.map(function (u) {
                    var doc = new DOMParser().parseFromString(u.note || '', 'text/html');
                    var bio = esc((doc.body.textContent || '').trim().slice(0, 120));
                    return '<a href="' + base + '/@' + encodeURIComponent(u.acct) + '" style="display:flex; align-items:center; gap:12px; padding:12px 14px; border:1px solid var(--border-color); border-radius:12px; text-decoration:none; color:inherit; background:var(--surface-subtle);">' +
                        '<img src="' + pUrl(u.avatar) + '" alt="" style="width:44px; height:44px; border-radius:50%; object-fit:cover;">' +
                        '<div style="min-width:0; flex:1;"><div style="font-weight:700; font-size:14.5px;">' + esc(u.display_name || u.username) + '</div>' +
                        '<div style="font-size:12.5px; color:var(--text-muted);">@' + esc(u.acct) + '</div>' +
                        (bio ? '<div style="font-size:12.5px; color:var(--text-muted); margin-top:4px; overflow:hidden; text-overflow:ellipsis; white-space:nowrap;">' + bio + '</div>' : '') +
                        '</div><span class="explore-posts-badge">' + (u.statuses_count || 0) + ' <?= addslashes(__('explore_posts_count', 'posts')) ?></span></a>';
                }).join('') + '</div>';
            } else if (tab === 'news') {
                var resN = await fetch('/api/v1/trends/links?limit=15', { headers: headers });
                var links = await resN.json();
                if (!Array.isArray(links) || links.length === 0) {
                    container.innerHTML = '<div style="text-align:center; padding: 30px; color: var(--text-muted);"><?= addslashes(__('explore_no_news', 'No trending links yet.')) ?></div>';
                    return;
                }
                var first = links[0];
                var firstUses = (first.history && first.history[0]) ? first.history[0].uses : 1;
                var html = '<div style="padding:12px 16px;"><a class="explore-news-hero" href="' + esc(first.url) + '" target="_blank" rel="noopener noreferrer">' +
                    (first.image ? '<img src="' + pUrl(first.image) + '" alt="">' : '') +
                    '<div style="padding:14px 16px;"><div style="font-size:12px; color:var(--text-muted); margin-bottom:4px;">' + esc(first.provider_name || '') + '</div>' +
                    '<div style="font-size:17px; font-weight:700; line-height:1.3; margin-bottom:10px;">' + esc(first.title) + '</div>' +
                    '<span class="explore-posts-badge">' + firstUses + ' <?= addslashes(__('explore_posts_count', 'posts')) ?></span></div></a>';
                if (links.length > 1) {
                    html += '<div style="border:1px solid var(--border-color); border-radius:14px; overflow:hidden;">' + links.slice(1).map(function (l) {
                        var uses = (l.history && l.history[0]) ? l.history[0].uses : 1;
                        return '<a class="explore-news-row" href="' + esc(l.url) + '" target="_blank" rel="noopener noreferrer">' +
                            '<div style="min-width:0; flex:1;"><div style="font-size:12px; color:var(--text-muted); margin-bottom:3px;">' + esc(l.provider_name || '') + '</div>' +
                            '<div style="font-size:14.5px; font-weight:700; line-height:1.3; margin-bottom:8px;">' + esc(l.title) + '</div>' +
                            '<span class="explore-posts-badge">' + uses + ' <?= addslashes(__('explore_posts_count', 'posts')) ?></span></div>' +
                            (l.image ? '<img class="explore-news-thumb" src="' + pUrl(l.image) + '" alt="">' : '') + '</a>';
                    }).join('') + '</div>';
                }
                html += '</div>';
                container.innerHTML = html;
            }
        } catch (err) {
            console.error(err);
            container.innerHTML = '<div style="text-align:center; padding: 30px; color: var(--error, #ef4444);"><?= addslashes(__('explore_error', 'Error loading Explore.')) ?></div>';
        }
    };

    window.initExplorePage = function () {
        var attempts = 0;
        function start() {
            if (typeof createThreadTootElement === 'function' || attempts++ > 30) {
                window.switchExploreTab('posts');
            } else {
                setTimeout(start, 60);
            }
        }
        start();
    };

    if (document.readyState === 'loading') {
        document.addEventListener('DOMContentLoaded', window.initExplorePage);
    } else {
        window.initExplorePage();
    }
})();
</script>
