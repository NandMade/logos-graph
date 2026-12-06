// Progressive enhancement for the curriculum page. Without this file (or
// without JavaScript) every view and link still works: the server renders
// both views, and every unit is a normal link to its full page.
document.addEventListener('alpine:init', () => {
  window.Alpine.data('curriculum', (initialView) => ({
    view: initialView === 'graph' ? 'graph' : 'sequence',
    panelOpen: false,
    panelHTML: '',
    current: '',
    loading: false,

    init() {
      history.replaceState({ view: this.view }, '', location.href);
    },

    setView(v) {
      this.view = v;
      const url = new URL(location.href);
      url.searchParams.set('view', v);
      history.replaceState({ view: v }, '', url);
    },

    // One delegated handler: any /nodes/ link or [data-href] row opens the
    // drill-down panel. Modified clicks (new tab etc.) keep browser behaviour.
    navigate(e) {
      if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
      const link = e.target.closest('a[href]');
      if (link && !link.getAttribute('href').startsWith('/nodes/')) return;
      if (link && link.closest('.panel-bar')) return; // "Open full page"
      const row = e.target.closest('[data-href]');
      const href = link ? link.getAttribute('href') : row && row.dataset.href;
      if (!href) return;
      if (!link && (e.target.closest('summary') || window.getSelection().toString())) return;
      e.preventDefault();
      this.open(href);
    },

    async open(href, push = true) {
      this.loading = true;
      this.panelOpen = true;
      try {
        const sep = href.includes('?') ? '&' : '?';
        const res = await fetch(href + sep + 'fragment=1', {
          headers: { Accept: 'text/html' },
          credentials: 'same-origin',
        });
        if (!res.ok) throw new Error('HTTP ' + res.status);
        this.panelHTML = await res.text();
        this.current = href;
        if (push) history.pushState({ view: this.view, panel: href }, '', href);
        this.$nextTick(() => {
          this.$refs.panel.scrollTop = 0;
          this.$refs.panel.focus({ preventScroll: true });
        });
      } catch (err) {
        window.location.href = href; // fall back to the full SSR page
      } finally {
        this.loading = false;
      }
    },

    close() {
      if (!this.panelOpen) return;
      this.panelOpen = false;
      history.pushState({ view: this.view }, '', '/curriculum?view=' + this.view);
    },

    onPop(e) {
      const st = e.state || {};
      if (st.view) this.view = st.view;
      if (st.panel) this.open(st.panel, false);
      else this.panelOpen = false;
    },

    expandAll(open) {
      this.$root.querySelectorAll('#graph-view details').forEach((d) => { d.open = open; });
    },
  }));
});
