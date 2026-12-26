(() => {
  'use strict';

  const byId = (id) => document.getElementById(id);
  const elements = {
    views: {
      home: byId('home-view'),
      loading: byId('loading-view'),
      card: byId('card-view'),
      error: byId('error-view')
    },
    form: byId('create-form'),
    titleInput: byId('card-title'),
    sizeInput: byId('card-size'),
    itemsInput: byId('card-items'),
    itemCount: byId('item-count'),
    itemHelp: byId('item-help'),
    formError: byId('form-error'),
    createButton: byId('create-button'),
    createButtonLabel: byId('create-button-label'),
    sharedTitle: byId('shared-title'),
    cardSubtitle: byId('card-subtitle'),
    grid: byId('bingo-grid'),
    connectionStatus: byId('connection-status'),
    connectionLabel: byId('connection-label'),
    progressText: byId('progress-text'),
    progressTrack: byId('progress-track'),
    progressBar: byId('progress-bar'),
    copyButton: byId('copy-button'),
    resetButton: byId('reset-button'),
    errorMessage: byId('error-message'),
    toast: byId('toast')
  };

  const state = {
    card: null,
    events: null,
    pending: new Set(),
    routeVersion: 0,
    toastTimer: null
  };

  function showView(name) {
    Object.entries(elements.views).forEach(([viewName, view]) => {
      view.hidden = viewName !== name;
    });
  }

  function setFormError(message = '') {
    elements.formError.textContent = message;
    elements.formError.hidden = !message;
  }

  function parseItems() {
    return elements.itemsInput.value
      .split('\n')
      .map((item) => item.trim())
      .filter(Boolean);
  }

  function requiredItemCount() {
    const size = Number(elements.sizeInput.value);
    return size * size - (size % 2);
  }

  function updateItemCount() {
    const count = parseItems().length;
    const required = requiredItemCount();
    const hasFreeSpace = Number(elements.sizeInput.value) % 2 === 1;
    elements.itemCount.textContent = `${count} / ${required}`;
    elements.itemCount.classList.toggle('valid', count === required);
    elements.itemHelp.textContent = `Add exactly ${required} non-empty lines.${hasFreeSpace ? ' The center square is free.' : ''}`;
  }

  async function api(path, options = {}) {
    const headers = { ...(options.headers || {}) };
    if (options.body) {
      headers['Content-Type'] = 'application/json';
    }

    let response;
    try {
      response = await fetch(path, { ...options, headers });
    } catch {
      throw new Error('Cannot reach the server. Check your connection and try again.');
    }

    const data = await response.json().catch(() => ({}));
    if (!response.ok) {
      throw new Error(data.error || `Request failed (${response.status}).`);
    }
    return data;
  }

  function showToast(message) {
    window.clearTimeout(state.toastTimer);
    elements.toast.textContent = message;
    elements.toast.hidden = false;
    state.toastTimer = window.setTimeout(() => {
      elements.toast.hidden = true;
    }, 3400);
  }

  function setConnection(status) {
    const labels = {
      connecting: 'Connecting…',
      live: 'Live · everyone in sync',
      reconnecting: 'Reconnecting…'
    };
    elements.connectionStatus.dataset.state = status;
    elements.connectionLabel.textContent = labels[status];
  }

  function disconnectEvents() {
    if (state.events) {
      state.events.close();
      state.events = null;
    }
  }

  function connectEvents() {
    if (!state.card) {
      return;
    }
    disconnectEvents();
    const cardID = state.card.id;
    const source = new EventSource(`/api/cards/${encodeURIComponent(cardID)}/events`);
    state.events = source;
    setConnection('connecting');

    source.addEventListener('open', () => {
      if (state.card && state.card.id === cardID) {
        setConnection('live');
      }
    });
    source.addEventListener('card', (event) => {
      if (!state.card || state.card.id !== cardID) {
        return;
      }
      try {
        applyCard(JSON.parse(event.data));
        setConnection('live');
      } catch {
        setConnection('reconnecting');
      }
    });
    source.addEventListener('error', () => {
      if (state.card && state.card.id === cardID) {
        setConnection('reconnecting');
      }
    });
  }

  function applyCard(card) {
    if (!card || !state.card || card.id !== state.card.id) {
      return;
    }
    if (card.version <= state.card.version) {
      return;
    }
    state.card = card;
    renderCard();
  }

  function showCard(card) {
    state.card = card;
    document.title = `${card.title} · Bingo Together`;
    showView('card');
    renderCard();
  }

  function renderCard() {
    const card = state.card;
    if (!card) {
      return;
    }

    const activeIndex = document.activeElement && document.activeElement.dataset
      ? document.activeElement.dataset.index
      : null;
    elements.sharedTitle.textContent = card.title;
    elements.grid.style.setProperty('--grid-size', card.size);
    elements.grid.replaceChildren();

    card.squares.forEach((square, index) => {
      const button = document.createElement('button');
      const pending = state.pending.has(index);
      button.type = 'button';
      button.className = 'bingo-square';
      button.dataset.index = String(index);
      button.setAttribute('aria-pressed', String(square.checked));
      button.setAttribute('aria-label', `${square.text}${square.free ? ', free square' : square.checked ? ', checked' : ', not checked'}`);
      button.disabled = square.free || pending;
      button.classList.toggle('free', square.free);
      button.classList.toggle('pending', pending);

      const text = document.createElement('span');
      text.className = 'square-text';
      text.textContent = square.text;
      button.append(text);

      if (square.checked) {
        const check = document.createElement('span');
        check.className = 'square-check';
        check.setAttribute('aria-hidden', 'true');
        check.textContent = '✓';
        button.append(check);
      }
      elements.grid.append(button);
    });

    updateProgress();
    if (activeIndex !== null) {
      const replacement = elements.grid.querySelector(`[data-index="${activeIndex}"]`);
      if (replacement && !replacement.disabled) {
        replacement.focus({ preventScroll: true });
      }
    }
  }

  function updateProgress() {
    const card = state.card;
    const playable = card.squares.filter((square) => !square.free);
    const checked = playable.filter((square) => square.checked).length;
    const total = playable.length;
    const percentage = total === 0 ? 0 : Math.round((checked / total) * 100);
    const hasFreeSpace = card.squares.some((square) => square.free);

    elements.cardSubtitle.textContent = `${card.size} × ${card.size} · ${total} squares${hasFreeSpace ? ' + free space' : ''}`;
    elements.progressText.textContent = `${checked} of ${total} checked`;
    elements.progressBar.style.width = `${percentage}%`;
    elements.progressTrack.setAttribute('aria-valuenow', String(percentage));
    elements.progressTrack.setAttribute('aria-valuetext', `${checked} of ${total} squares checked`);
  }

  function showHome() {
    disconnectEvents();
    state.card = null;
    state.pending.clear();
    document.title = 'Bingo Together';
    setFormError();
    showView('home');
  }

  function navigateHome() {
    state.routeVersion++;
    history.pushState({}, '', '/');
    showHome();
  }

  async function loadCard(cardID, routeVersion) {
    disconnectEvents();
    state.card = null;
    state.pending.clear();
    showView('loading');

    try {
      const card = await api(`/api/cards/${encodeURIComponent(cardID)}`);
      if (routeVersion !== state.routeVersion) {
        return;
      }
      showCard(card);
      connectEvents();
    } catch (error) {
      if (routeVersion !== state.routeVersion) {
        return;
      }
      elements.errorMessage.textContent = error.message;
      showView('error');
    }
  }

  function route() {
    const routeVersion = ++state.routeVersion;
    const cardID = new URLSearchParams(window.location.search).get('card');
    if (!cardID) {
      showHome();
      return;
    }
    loadCard(cardID, routeVersion);
  }

  elements.form.addEventListener('submit', async (event) => {
    event.preventDefault();
    const title = elements.titleInput.value.trim();
    const size = Number(elements.sizeInput.value);
    const items = parseItems();
    const required = requiredItemCount();

    if (!title) {
      setFormError('Give your card a title.');
      elements.titleInput.focus();
      return;
    }
    if (items.length !== required) {
      setFormError(`Add exactly ${required} non-empty square ideas. You currently have ${items.length}.`);
      elements.itemsInput.focus();
      return;
    }

    setFormError();
    elements.createButton.disabled = true;
    elements.createButton.setAttribute('aria-busy', 'true');
    elements.createButtonLabel.textContent = 'Creating…';

    try {
      const card = await api('/api/cards', {
        method: 'POST',
        body: JSON.stringify({ title, size, items })
      });
      const url = new URL('/', window.location.origin);
      url.searchParams.set('card', card.id);
      history.pushState({ card: card.id }, '', `${url.pathname}${url.search}`);
      state.routeVersion++;
      showCard(card);
      connectEvents();
      showToast('Your card is ready. Copy the invite link to play together.');
    } catch (error) {
      setFormError(error.message);
    } finally {
      elements.createButton.disabled = false;
      elements.createButton.removeAttribute('aria-busy');
      elements.createButtonLabel.textContent = 'Create & share';
    }
  });

  elements.grid.addEventListener('click', async (event) => {
    const button = event.target.closest('.bingo-square');
    if (!button || !elements.grid.contains(button) || !state.card) {
      return;
    }

    const index = Number(button.dataset.index);
    const square = state.card.squares[index];
    if (!square || square.free || state.pending.has(index)) {
      return;
    }

    const cardID = state.card.id;
    state.pending.add(index);
    button.disabled = true;
    button.classList.add('pending');

    try {
      const updated = await api(`/api/cards/${encodeURIComponent(cardID)}/squares/${index}`, {
        method: 'PUT',
        body: JSON.stringify({ checked: !square.checked })
      });
      applyCard(updated);
    } catch (error) {
      showToast(error.message);
    } finally {
      state.pending.delete(index);
      if (state.card && state.card.id === cardID) {
        renderCard();
      }
    }
  });

  elements.resetButton.addEventListener('click', async () => {
    if (!state.card || !window.confirm('Reset every checked square on this shared card?')) {
      return;
    }
    const cardID = state.card.id;
    elements.resetButton.disabled = true;
    try {
      const updated = await api(`/api/cards/${encodeURIComponent(cardID)}/reset`, { method: 'POST' });
      applyCard(updated);
      showToast('Card reset for everyone.');
    } catch (error) {
      showToast(error.message);
    } finally {
      elements.resetButton.disabled = false;
    }
  });

  function fallbackCopy(text) {
    const textarea = document.createElement('textarea');
    textarea.value = text;
    textarea.style.position = 'fixed';
    textarea.style.opacity = '0';
    document.body.append(textarea);
    textarea.select();
    const copied = document.execCommand('copy');
    textarea.remove();
    if (!copied) {
      throw new Error('Copy failed');
    }
  }

  elements.copyButton.addEventListener('click', async () => {
    if (!state.card) {
      return;
    }
    const url = new URL('/', window.location.origin);
    url.searchParams.set('card', state.card.id);
    try {
      if (navigator.clipboard && window.isSecureContext) {
        await navigator.clipboard.writeText(url.toString());
      } else {
        fallbackCopy(url.toString());
      }
      showToast('Invite link copied. Anyone with it can join this card.');
    } catch {
      showToast('Could not copy automatically. Copy the URL from your address bar.');
    }
  });

  elements.sizeInput.addEventListener('change', updateItemCount);
  elements.itemsInput.addEventListener('input', updateItemCount);
  byId('home-button').addEventListener('click', navigateHome);
  byId('error-home-button').addEventListener('click', navigateHome);
  byId('brand-link').addEventListener('click', (event) => {
    if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) {
      return;
    }
    event.preventDefault();
    navigateHome();
  });
  window.addEventListener('popstate', route);

  updateItemCount();
  route();

  if ('serviceWorker' in navigator && (window.location.protocol === 'https:' || ['localhost', '127.0.0.1'].includes(window.location.hostname))) {
    window.addEventListener('load', () => {
      navigator.serviceWorker.register('/sw.js').catch(() => {});
    });
  }
})();
