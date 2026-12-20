interface RouteItem {
  path: string;
  kind: string;
  file: string;
}

interface ServiceItem {
  name: string;
  port: number | string;
  protocol: string;
}

interface ProjectInfo {
  name?: string;
  env?: string;
  root?: string;
  version?: string;
  go_version?: string;
  platform?: string;
  services?: ServiceItem[];
  workers?: string[];
  routes?: RouteItem[];
  config?: Record<string, unknown>;
}

interface PulseData {
  goroutines: number;
  alloc_mb: number;
  sys_mb: number;
  total_alloc_mb: number;
  num_gc: number;
  uptime_seconds: number;
  timestamp: string;
}

interface DashboardState {
  info: ProjectInfo | null;
  routes: RouteItem[];
}

const state: DashboardState = {
  info: null,
  routes: [],
};

function escapeHTML(str: unknown): string {
  if (str === null || str === undefined) return '';
  return String(str)
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

function formatUptime(s: number): string {
  if (s < 60) return s + 's';
  const m = Math.floor(s / 60);
  const rem = s % 60;
  if (m < 60) return m + 'm ' + rem + 's';
  const h = Math.floor(m / 60);
  return h + 'h ' + (m % 60) + 'm';
}

function setText(id: string, value: string): void {
  const el = document.getElementById(id);
  if (el) el.textContent = value;
}

function renderRoutes(routes: RouteItem[]): void {
  setText('route-count', String(routes.length));
  const tbody = document.getElementById('routes-body');
  if (!tbody) return;
  if (routes.length === 0) {
    tbody.innerHTML = '<tr><td colspan="3" class="kui-text-center kui-text-muted">No routes matched.</td></tr>';
    return;
  }
  tbody.innerHTML = routes.map((r) => {
    let badgeClass = 'kui-badge-info';
    if (r.kind === 'api') badgeClass = 'kui-badge-primary';
    if (r.kind === 'content') badgeClass = 'kui-badge-success';
    return '<tr>'
      + '<td><code class="kui-font-semibold">' + escapeHTML(r.path) + '</code></td>'
      + '<td><span class="kui-badge ' + badgeClass + '">' + escapeHTML(r.kind) + '</span></td>'
      + '<td><code class="kui-text-muted">' + escapeHTML(r.file) + '</code></td>'
      + '</tr>';
  }).join('');
}

function filterRoutes(q: string): void {
  const term = (q || '').toLowerCase();
  const filtered = state.routes.filter(
    (r) => r.path.toLowerCase().includes(term) || r.file.toLowerCase().includes(term),
  );
  renderRoutes(filtered);
}

function switchTab(name: string, activeBtn: Element): void {
  document.querySelectorAll('[data-krew-tab]').forEach((b) => {
    b.classList.remove('kui-tab-active', 'active');
    b.setAttribute('aria-selected', 'false');
  });
  document.querySelectorAll('[data-krew-panel]').forEach((p) => {
    p.classList.add('kui-hidden');
  });
  activeBtn.classList.add('kui-tab-active', 'active');
  activeBtn.setAttribute('aria-selected', 'true');
  const panel = document.getElementById('panel-' + name);
  if (panel) panel.classList.remove('kui-hidden');
}

function renderKVGrid(id: string, entries: Array<[string, string]>): void {
  const grid = document.getElementById(id);
  if (!grid) return;
  grid.innerHTML = entries.map(([k, v]) => (
    '<div class="kui-card kui-p-3">'
    + '<div class="kui-text-xs kui-text-muted kui-font-semibold kui-uppercase">' + escapeHTML(k) + '</div>'
    + '<div class="kui-font-mono kui-text-sm kui-mt-1 kui-break-all">' + escapeHTML(v) + '</div>'
    + '</div>'
  )).join('');
}

function connectSSE(): void {
  const feed = document.getElementById('log-feed');
  const dot = document.getElementById('pulse-dot');
  const statusText = document.getElementById('stream-status');
  if (typeof EventSource === 'undefined') return;

  const es = new EventSource('/api/events');
  es.addEventListener('pulse', (e: Event) => {
    try {
      const msg = e as MessageEvent;
      const data = JSON.parse(msg.data) as PulseData;
      setText('stat-goroutines', String(data.goroutines));
      setText('stat-alloc', data.alloc_mb.toFixed(2) + ' MB');
      setText('stat-sys', 'Sys: ' + data.sys_mb.toFixed(2) + ' MB (Total: ' + data.total_alloc_mb.toFixed(2) + ' MB)');
      setText('stat-gc', String(data.num_gc));
      setText('stat-uptime', formatUptime(data.uptime_seconds));

      if (dot) {
        dot.classList.remove('kui-status-dot-warn');
        dot.classList.add('kui-status-dot-ok');
      }
      if (statusText) statusText.textContent = 'LIVE STREAM';

      if (feed) {
        const entry = document.createElement('div');
        entry.className = 'kui-font-mono kui-text-xs kui-py-1 kui-border-b';
        const tsPart = (data.timestamp.split('T')[1] || '').replace('Z', '');
        entry.textContent = '[' + tsPart + '] pulse telemetry: goroutines='
          + data.goroutines + ', alloc=' + data.alloc_mb.toFixed(2)
          + 'MB, num_gc=' + data.num_gc;
        feed.prepend(entry);
        if (feed.children.length > 50 && feed.lastChild) {
          feed.removeChild(feed.lastChild);
        }
      }
    } catch {
      // Ignore malformed pulse frames.
    }
  });

  es.onerror = () => {
    if (dot) {
      dot.classList.remove('kui-status-dot-ok');
      dot.classList.add('kui-status-dot-warn');
    }
    if (statusText) statusText.textContent = 'RECONNECTING';
  };
}

function init(): void {
  const dataEl = document.getElementById('krew-dashboard-data');
  if (dataEl && dataEl.textContent) {
    try {
      state.info = JSON.parse(dataEl.textContent) as ProjectInfo;
    } catch {
      state.info = null;
    }
  }

  document.querySelectorAll('[data-krew-tab]').forEach((btn) => {
    btn.addEventListener('click', () => {
      const name = btn.getAttribute('data-krew-tab');
      if (name) switchTab(name, btn);
    });
  });

  const filterInput = document.getElementById('route-filter') as HTMLInputElement | null;
  if (filterInput) {
    filterInput.addEventListener('input', () => filterRoutes(filterInput.value));
  }

  if (!state.info) return;
  setText('brand-project', state.info.name || 'Krewire App');
  setText('val-env', state.info.env || 'local');
  setText('stat-platform', (state.info.platform || '') + ' (' + (state.info.go_version || '') + ')');

  state.routes = state.info.routes || [];
  renderRoutes(state.routes);

  const svcsBody = document.getElementById('services-body');
  if (svcsBody && state.info.services && state.info.services.length > 0) {
    svcsBody.innerHTML = state.info.services.map((s) => (
      '<tr>'
      + '<td><strong>' + escapeHTML(s.name) + '</strong></td>'
      + '<td><code>:' + escapeHTML(s.port) + '</code></td>'
      + '<td><span class="kui-badge kui-badge-primary">' + escapeHTML(s.protocol) + '</span></td>'
      + '</tr>'
    )).join('');
  }

  const workersBody = document.getElementById('workers-body');
  if (workersBody && state.info.workers && state.info.workers.length > 0) {
    workersBody.innerHTML = state.info.workers
      .map((w) => '<div class="kui-py-1">&bull; ' + escapeHTML(w) + '</div>')
      .join('');
  }

  renderKVGrid('env-grid', [
    ['Project Root', state.info.root || ''],
    ['Go Toolchain', state.info.go_version || ''],
    ['Architecture', state.info.platform || ''],
    ['Krewire Version', state.info.version || ''],
  ]);

  const cfg = state.info.config || {};
  renderKVGrid('cfg-grid', Object.entries(cfg).map(([k, v]) => [k, String(v)]));

  connectSSE();
}

window.addEventListener('DOMContentLoaded', init);
