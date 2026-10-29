JSON.stringify(
  Array.from(document.querySelectorAll('*')).filter(
    el => el.innerText && el.innerText.trim() === 'Каталог' && el.children.length <= 2
  ).slice(0,10).map(el => ({
    tag: el.tagName,
    text: el.innerText.trim().slice(0,20),
    href: el.getAttribute && el.getAttribute('href'),
    role: el.getAttribute && el.getAttribute('role'),
    cls: String(el.className).slice(0,100),
    visible: el.offsetParent !== null
  }))
)
