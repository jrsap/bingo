fetch('/api/health')
  .then((response) => response.json())
  .then(() => {
    document.querySelector('#status').textContent = 'Server connected.';
  })
  .catch(() => {
    document.querySelector('#status').textContent = 'Server unavailable.';
  });
