(function(){
  var links = Array.from(document.querySelectorAll('a')).filter(
    a => a.getAttribute('href') && a.getAttribute('href').indexOf('/access') !== -1
  );
  if (!links.length) return "NO_LINK";
  links[0].click();
  return "CLICKED:" + links[0].getAttribute('href');
})()
