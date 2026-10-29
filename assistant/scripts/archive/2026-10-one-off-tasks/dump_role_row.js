JSON.stringify(
  Array.from(document.querySelectorAll('.fc-form-row')).map(r=>{
    var kids = [];
    function walk(n){
      if (n.nodeType===1 && n.children.length===0 && (n.innerText||'').trim()) {
        kids.push({tag:n.tagName, t:n.innerText.trim().slice(0,50), cls:String(n.className).slice(0,60)});
      } else if (n.nodeType===3 && (n.textContent||'').trim().slice(0,30)) {
        kids.push({t:n.textContent.trim().slice(0,30), node:'text'});
      }
      for (var i=0;i<n.children.length;i++) walk(n.children[i]);
    }
    walk(r);
    return {rowText:(r.innerText||'').trim().slice(0,120), kids: kids.slice(0,25)};
  })
)
