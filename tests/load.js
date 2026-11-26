// k6 run -e GATEWAY=http://localhost:8080 -e ACCESS_COOKIE=... -e SKU=CH-01 tests/load.js
import http from 'k6/http';
import {check} from 'k6';
import {randomString} from 'https://jslib.k6.io/k6-utils/1.4.0/index.js';

export const options={scenarios:{
 orderCreation:{executor:'shared-iterations',vus:20,iterations:100,exec:'orderCreation'},
 stockRead:{executor:'constant-vus',vus:5,duration:'20s',exec:'stockRead'},
}};
const base=__ENV.GATEWAY||'http://localhost:8080';
const sku=__ENV.SKU||'CH-01';
export function orderCreation(){
 const response=http.post(base+'/api/v1/orders',JSON.stringify({items:[{sku,quantity:1}],scenario:'failure'}),{
  headers:{'Content-Type':'application/json','X-Commerce-Action':'1','Idempotency-Key':randomString(32)},
  cookies:{access:__ENV.ACCESS_COOKIE},
 });
 check(response,{'order queued':r=>r.status===201});
}
export function stockRead(){
 const response=http.get(base+'/api/v1/inventory',{cookies:{access:__ENV.OPERATIONS_ACCESS_COOKIE}});
 check(response,{'stock list served':r=>r.status===200});
}
