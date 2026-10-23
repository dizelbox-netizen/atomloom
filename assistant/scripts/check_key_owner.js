(function(){
  // Попытка: IAM API — получить информацию об API-ключе (ключ принадлежит SA).
  // API: GET https://iam.api.cloud.yandex.net/iam/v1/apiKeys/{id}
  var keyId = 'ajef4s6dkf6lqhrjlam9';
  return new Promise(function(resolve){
    fetch('https://iam.api.cloud.yandex.net/iam/v1/apiKeys/' + keyId, {headers:{'Content-Type':'application/json'}})
      .then(function(r){ return r.text().then(function(t){return {status:r.status, body:t.slice(0,800)};}); })
      .then(resolve)
      .catch(function(e){ resolve({error:String(e)}); });
  }).then(function(x){ return JSON.stringify(x); });
})()
