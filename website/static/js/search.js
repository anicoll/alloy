// Client-side search over the JSON index Hugo emits for the home page
// (website/layouts/index.json). No server, no third-party service.
(function () {
  var form = document.querySelector('.search');
  var input = form.querySelector('input');
  var box = form.querySelector('.results');
  var index = null;

  function load() {
    if (index) return Promise.resolve(index);
    return fetch('index.json', { cache: 'force-cache' })
      .then(function (r) { return r.json(); })
      .then(function (pages) { index = pages; return pages; });
  }

  function run(q) {
    var needle = q.trim().toLowerCase();
    if (!needle) { box.hidden = true; box.innerHTML = ''; return; }
    load().then(function (pages) {
      var hits = pages.filter(function (p) {
        return p.title.toLowerCase().indexOf(needle) !== -1 ||
          p.content.toLowerCase().indexOf(needle) !== -1;
      }).slice(0, 8);
      box.innerHTML = hits.length
        ? hits.map(function (p) {
            return '<a href="' + p.url + '">' + p.title.replace(/</g, '&lt;') + '</a>';
          }).join('')
        : '<span class="none">No matches</span>';
      box.hidden = false;
    });
  }

  input.addEventListener('input', function () { run(input.value); });
  form.addEventListener('submit', function (e) { e.preventDefault(); });
  document.addEventListener('click', function (e) {
    if (!form.contains(e.target)) { box.hidden = true; }
  });
})();
