import {randomUUID} from 'node:crypto';
import Ajv2020 from 'ajv/dist/2020';
import addFormats from 'ajv-formats';
import {readFileSync} from 'node:fs';
import {resolve} from 'node:path';
import {expect,test,type Page} from '@playwright/test';

const admin=process.env.ADMIN_URL??'http://localhost:3001';
const demoPassword=process.env.DEMO_PASSWORD??'';
const headers={'X-Commerce-Action':'1'};
const password='integration-password-2026';

async function signIn(page:Page,email:string,secret:string){
 await page.getByLabel('Email').fill(email);
 await page.getByLabel('Password').fill(secret);
 await page.getByRole('button',{name:'Sign in',exact:true}).click();
}
async function register(page:Page){
 const email=`e2e-${randomUUID()}@commercehub.test`;
 await page.goto('/register');
 await page.getByLabel('Email').fill(email);
 await page.getByLabel('Password').fill(password);
 await page.getByRole('button',{name:'Create account'}).click();
 await expect(page.getByRole('heading',{name:'My account'})).toBeVisible();
 await page.getByRole('button',{name:'Sign out'}).click();
 await signIn(page,email,password);
 await expect(page.getByText(email)).toBeVisible();
 return email;
}
async function checkout(page:Page,name:string,scenario:'success'|'failure'){
 await page.goto('/products?q='+encodeURIComponent(name));
 await page.getByRole('link',{name:new RegExp(name)}).click();
 await page.getByRole('button',{name:'Add to bag'}).click();
 await page.getByRole('link',{name:'View bag'}).click();
 await page.getByRole('link',{name:'Checkout',exact:true}).click();
 await page.getByLabel('Simulated payment').selectOption(scenario);
 await page.getByRole('button',{name:'Place order'}).click();
 await expect(page.getByRole('heading',{name:'Order received'})).toBeVisible();
 await expect(page.getByText(scenario==='success'?'CONFIRMED':'FAILED',{exact:true})).toBeVisible();
}
test('register, sign in, browse, buy and view order history',async({page})=>{
 await register(page);
 await checkout(page,'Studio Headphones','success');
 await page.goto('/orders');
 await expect(page.getByRole('link',{name:/CONFIRMED/})).toBeVisible();
 await page.getByRole('link',{name:/CONFIRMED/}).click();
 await expect(page.getByRole('heading',{name:'Order details'})).toBeVisible();
 expect((await page.request.get('/api/v1/manage/products')).status()).toBe(403);
 await page.goto(admin);
 await expect(page.getByRole('heading',{name:'Operations access'})).toBeVisible();
});
test('seller creates inventory and declined checkout returns stock',async({page,browser})=>{
 expect(demoPassword,'Set DEMO_PASSWORD to the seeded test password').not.toBe('');
 const name='Field Notebook '+randomUUID().slice(0,6);
 const sku='E2E-'+randomUUID().slice(0,8);
 const sellerContext=await browser.newContext();
 try {
  const seller=await sellerContext.newPage();
  await seller.goto(admin+'/login');
  await signIn(seller,'seller@commercehub.test',demoPassword);
  await expect(seller.getByRole('heading',{name:'Dashboard'})).toBeVisible();
  await seller.getByRole('link',{name:'Products',exact:true}).click();
  await seller.getByRole('link',{name:'Add product'}).click();
  await seller.getByLabel('Product name').fill(name);
  await seller.getByRole('combobox',{name:'Collection',exact:true}).selectOption('accessories');
  await seller.getByLabel('SKU',{exact:true}).fill(sku);
  await seller.getByLabel('Price in cents').fill('2199');
  await seller.getByRole('button',{name:'Save product'}).click();
  await expect(seller.getByRole('heading',{name:'Products'})).toBeVisible();
  await expect(seller.getByText(name,{exact:true})).toBeVisible();
  await expect.poll(async()=>(await seller.request.put(admin+'/api/v1/inventory/'+sku,{headers,data:{available:1}})).status()).toBe(204);
  await register(page);
  await checkout(page,name,'failure');
  const inventory=await seller.request.get(admin+'/api/v1/inventory?limit=100');
  expect(inventory.ok()).toBeTruthy();
  expect(await inventory.json()).toContainEqual({sku,available:1});
  expect((await seller.request.get(admin+'/api/v1/payments')).status()).toBe(403);
 } finally {await sellerContext.close()}
});

test('live product and category responses match OpenAPI',async({request})=>{
 const contract=JSON.parse(readFileSync(resolve('packages/contracts/openapi.json'),'utf8'));
 const ajv=new Ajv2020({strictSchema:false});
 addFormats(ajv);
 for(const path of ['/products','/categories']){
  const response=await request.get('/api/v1'+path);
  expect(response.status()).toBe(200);
  const content=contract.paths[path].get.responses['200'].content['application/json'];
  const validate=ajv.compile({...content.schema,components:contract.components});
  expect(validate(await response.json()),JSON.stringify(validate.errors)).toBe(true);
 }
});

test('retrying a checkout key creates one payment and cancellation refunds it',async({page,browser})=>{
 await register(page);
 const orderURL='/api/v1/orders';
 const retryHeaders={...headers,'Idempotency-Key':randomUUID()};
 const data={items:[{sku:'CH-02',quantity:1}],scenario:'success'};
 const [a,b]=await Promise.all([
  page.request.post(orderURL,{headers:retryHeaders,data}),
  page.request.post(orderURL,{headers:retryHeaders,data}),
 ]);
 expect([a.status(),b.status()].sort()).toEqual([200,201]);
 const order=await a.json();
 expect(await b.json()).toEqual(order);
 expect((await page.request.post(orderURL,{headers:retryHeaders,data:{...data,scenario:'failure'}})).status()).toBe(409);
 await expect.poll(async()=>(await (await page.request.get(orderURL+'/'+order.id)).json()).status).toBe('CONFIRMED');
 expect((await page.request.post(orderURL+'/'+order.id+'/cancel',{headers})).status()).toBe(204);
 expect((await page.request.post(orderURL+'/'+order.id+'/cancel',{headers})).status()).toBe(204);
 const context=await browser.newContext();
 try {
  const login=await context.request.post(admin+'/api/v1/auth/login',{headers,data:{email:'admin@commercehub.test',password:demoPassword}});
  expect(login.ok()).toBeTruthy();
  await expect.poll(async()=>{
   const response=await context.request.get(admin+'/api/v1/payments?limit=100');
   const payments=(await response.json()) as {orderId:string;status:string}[];
   return payments.filter(p=>p.orderId===order.id).map(p=>p.status);
  }).toEqual(['REFUNDED']);
 }finally{await context.close()}
});
test('category writes invalidate cached catalog responses',async({request})=>{
 const login=await request.post(admin+'/api/v1/auth/login',{headers,data:{email:'admin@commercehub.test',password:demoPassword}});
 expect(login.ok()).toBeTruthy();
 const path='/api/v1/categories';
 expect((await request.get(path)).status()).toBe(200);
 const slug='test-'+randomUUID().slice(0,8);
 const category={slug,name:'Temporary E2E collection'};
 const update=await request.put(path+'/'+slug,{headers,data:{name:category.name}});
 expect(update.status()).toBe(204);
 expect(await (await request.get(path)).json()).toContainEqual(category);
});

test('customer favorites persist, stay private, and can be removed', async ({page, browser, baseURL})=>{
 const products = await page.request.get('/api/v1/products?limit=1');
 const [product] = await products.json() as {id:string;name:string}[];
 const path = '/api/v1/favorites/'+product.id;
 expect((await page.request.put(path,{headers})).status()).toBe(401);

 await register(page);
 await page.goto('/products/'+product.id);
 await page.getByRole('button',{name:'Save to favorites'}).click();
 await expect(page.getByRole('button',{name:'Remove from favorites'})).toHaveAttribute('aria-pressed','true');
 expect((await page.request.put(path,{headers})).status()).toBe(204);

 const other = await browser.newContext({baseURL});
 try {
  const otherPage = await other.newPage();
  await register(otherPage);
  expect(await (await otherPage.request.get(path)).json()).toEqual({saved:false});
  expect((await otherPage.request.delete(path,{headers})).status()).toBe(204);
 } finally {
  await other.close();
 }

 await page.getByRole('link',{name:'Favorites',exact:true}).click();
 const saved = page.getByRole('link',{name:new RegExp(product.name.replace(/[.*+?^$${}()|[\]\\]/g,'\\$&'))});
 await expect(saved).toHaveCount(1);
 await page.reload();
 await saved.click();
 await page.getByRole('button',{name:'Remove from favorites'}).click();
 await expect(page.getByRole('button',{name:'Save to favorites'})).toBeEnabled();
 await page.getByRole('link',{name:'Favorites',exact:true}).click();
 await expect(page.getByText('No saved products on this page.')).toBeVisible();
});
