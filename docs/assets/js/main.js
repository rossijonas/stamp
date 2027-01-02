(function() {
  var root = document.documentElement;
  root.classList.add('js');

  function readStoredTheme() {
    try {
      return localStorage.getItem('theme');
    } catch (e) {
      return null;
    }
  }

  function writeStoredTheme(value) {
    try {
      localStorage.setItem('theme', value);
    } catch (e) {
      // storage unavailable — ignore
    }
  }

  // Theme toggle
  var stored = readStoredTheme();
  var prefersDark = window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches;
  var theme = (stored === 'light' || stored === 'dark') ? stored : (prefersDark ? 'dark' : 'light');

  function applyTheme(next) {
    root.setAttribute('data-theme', next);
    var toggle = document.getElementById('theme-toggle');
    if (!toggle) {
      return;
    }
    var target = next === 'dark' ? 'light' : 'dark';
    toggle.textContent = target === 'dark' ? 'Dark theme' : 'Light theme';
    toggle.setAttribute('aria-label', 'Switch to ' + target + ' theme');
  }

  applyTheme(theme);

  var themeButton = document.getElementById('theme-toggle');
  if (themeButton) {
    themeButton.addEventListener('click', function() {
      var current = root.getAttribute('data-theme');
      var next = current === 'dark' ? 'light' : 'dark';
      applyTheme(next);
      writeStoredTheme(next);
    });
  }

  if (window.matchMedia) {
    var media = window.matchMedia('(prefers-color-scheme: dark)');
    if (media.addEventListener) {
      media.addEventListener('change', function(event) {
        if (!readStoredTheme()) {
          applyTheme(event.matches ? 'dark' : 'light');
        }
      });
    }
  }

  // Mobile nav toggle
  var navToggle = document.querySelector('.nav-toggle');
  var siteHeader = document.querySelector('.site-header');
  if (navToggle && siteHeader) {
    var closeNav = function() {
      siteHeader.classList.remove('nav-open');
      navToggle.setAttribute('aria-expanded', 'false');
    };

    navToggle.addEventListener('click', function() {
      var open = siteHeader.classList.toggle('nav-open');
      navToggle.setAttribute('aria-expanded', open ? 'true' : 'false');
    });

    document.addEventListener('keydown', function(event) {
      if (event.key === 'Escape' && siteHeader.classList.contains('nav-open')) {
        closeNav();
        navToggle.focus();
      }
    });

    document.addEventListener('click', function(event) {
      if (siteHeader.classList.contains('nav-open') && !siteHeader.contains(event.target)) {
        closeNav();
      }
    });
  }

  // Tabs: install methods and workflow examples
  function initTabs(container) {
    var tabs = Array.prototype.slice.call(container.querySelectorAll('[role="tab"]'));
    if (!tabs.length) {
      return;
    }

    var panels = tabs.map(function(tab) {
      return document.getElementById(tab.getAttribute('aria-controls'));
    });

    function select(index, shouldFocus) {
      tabs.forEach(function(tab, tabIndex) {
        var selected = tabIndex === index;
        tab.setAttribute('aria-selected', selected ? 'true' : 'false');
        tab.setAttribute('tabindex', selected ? '0' : '-1');
        if (panels[tabIndex]) {
          panels[tabIndex].hidden = !selected;
        }
      });
      if (shouldFocus) {
        tabs[index].focus();
      }
    }

    tabs.forEach(function(tab, index) {
      tab.addEventListener('click', function() {
        select(index, false);
      });
      tab.addEventListener('keydown', function(event) {
        var next = null;
        if (event.key === 'ArrowRight') {
          next = (index + 1) % tabs.length;
        } else if (event.key === 'ArrowLeft') {
          next = (index - 1 + tabs.length) % tabs.length;
        } else if (event.key === 'Home') {
          next = 0;
        } else if (event.key === 'End') {
          next = tabs.length - 1;
        }
        if (next !== null) {
          event.preventDefault();
          select(next, true);
        }
      });
    });

    var initial = 0;
    tabs.forEach(function(tab, index) {
      if (tab.getAttribute('aria-selected') === 'true') {
        initial = index;
      }
    });
    select(initial, false);
  }

  document.querySelectorAll('[data-tabs]').forEach(initTabs);

  // Copy buttons
  function fallbackCopy(text) {
    var textarea = document.createElement('textarea');
    textarea.value = text;
    textarea.setAttribute('readonly', '');
    textarea.style.position = 'fixed';
    textarea.style.top = '-9999px';
    document.body.appendChild(textarea);
    textarea.select();
    var copied = false;
    try {
      copied = document.execCommand('copy');
    } catch (e) {
      copied = false;
    }
    document.body.removeChild(textarea);
    return copied;
  }

  var copyStatus = document.getElementById('copy-status');
  var copyStatusTimer = null;

  function announceCopy(copied) {
    if (copyStatus) {
      window.clearTimeout(copyStatusTimer);
      copyStatus.textContent = '';
      copyStatusTimer = window.setTimeout(function() {
        copyStatus.textContent = copied ? 'Copied command to clipboard' : 'Copy failed';
      }, 50);
    }
    if (!copied) {
      return;
    }
    return true;
  }

  document.querySelectorAll('.copy-button').forEach(function(button) {
    button.addEventListener('click', function() {
      var text = button.getAttribute('data-copy') || '';
      if (!text) {
        return;
      }
      var finish = function(copied) {
        var announced = announceCopy(copied);
        if (!announced) {
          return;
        }
        button.textContent = 'Copied';
        window.setTimeout(function() {
          button.textContent = 'Copy';
        }, 1600);
      };
      if (navigator.clipboard && navigator.clipboard.writeText) {
        navigator.clipboard.writeText(text).then(function() {
          finish(true);
        }, function() {
          finish(fallbackCopy(text));
        });
      } else {
        finish(fallbackCopy(text));
      }
    });
  });

  // Docs sidebar: active page and open ancestors
  function normalizePath(path) {
    var clean = path.replace(/index\.html$/, '').replace(/\.html$/, '');
    if (clean.length > 1 && clean.charAt(clean.length - 1) === '/') {
      clean = clean.slice(0, -1);
    }
    return clean;
  }

  var currentPath = normalizePath(window.location.pathname);
  document.querySelectorAll('.docs-sidebar a').forEach(function(link) {
    var href = link.getAttribute('href');
    if (!href || href.indexOf('http') === 0) {
      return;
    }
    var linkUrl;
    try {
      linkUrl = new URL(link.href, window.location.href);
    } catch (e) {
      return;
    }
    if (normalizePath(linkUrl.pathname) !== currentPath) {
      return;
    }
    link.classList.add('active');
    link.setAttribute('aria-current', 'page');
    var parent = link.parentElement;
    while (parent && parent !== document.body) {
      if (parent.tagName === 'DETAILS') {
        parent.open = true;
      }
      parent = parent.parentElement;
    }
  });

  // Latest version pill (issue #171): fetch the newest release tag once, cache
  // it for 24h to stay well under GitHub's 60 req/hr unauthenticated limit, and
  // hide the pill on any failure so the static site degrades gracefully.
  var versionPill = document.getElementById('version-pill');
  if (versionPill) {
    var VERSION_CACHE_KEY = 'stamp_latest_version';
    var VERSION_CACHE_TTL = 24 * 60 * 60 * 1000;

    function renderVersion(tag) {
      versionPill.textContent = tag;
      versionPill.hidden = false;
    }
    function hideVersion() {
      versionPill.hidden = true;
    }

    var cached = null;
    try {
      cached = JSON.parse(localStorage.getItem(VERSION_CACHE_KEY) || 'null');
    } catch (e) {
      cached = null;
    }
    if (cached && cached.tag && Date.now() - cached.ts < VERSION_CACHE_TTL) {
      renderVersion(cached.tag);
    } else {
      fetch('https://api.github.com/repos/rossijonas/stamp/releases/latest')
        .then(function(res) {
          if (!res.ok) { throw new Error('bad status ' + res.status); }
          return res.json();
        })
        .then(function(data) {
          if (!data || typeof data.tag_name !== 'string') { throw new Error('unexpected payload'); }
          renderVersion(data.tag_name);
          try {
            localStorage.setItem(VERSION_CACHE_KEY, JSON.stringify({ tag: data.tag_name, ts: Date.now() }));
          } catch (e) { /* storage unavailable — ignore */ }
        })
        .catch(hideVersion);
    }
  }
})();
