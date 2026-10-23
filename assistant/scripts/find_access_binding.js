JSON.stringify(
  Array.from(document.querySelectorAll('a')).filter(
    a => a.innerText && a.innerText.indexOf('Права доступа') !== -1
  ).map(a => ({t: a.innerText.trim().slice(0,60), href: a.getAttribute('href'), cls: String(a.className).slice(0,80)}))
)
