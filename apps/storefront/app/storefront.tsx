'use client';

import {useEffect,useRef,useState} from 'react';
import Image from 'next/image';
import Link from 'next/link';
import {useRouter} from 'next/navigation';
import {useMutation,useQuery,useQueryClient} from '@tanstack/react-query';
import {ShoppingBag,Search,UserRound,Package,Heart} from 'lucide-react';
import {api,Loading,Notice,price,type Account,type Category,type Order,type Product} from '../../../packages/ui/client';
import {AuthForm} from '../../../packages/ui/auth';
import {useCart} from './cart';

type Filters={q?:string;category?:string;sort?:string};
const categoryArt:Record<string,string>={electronics:'/electronics.png',fashion:'/fashion.png',home:'/home.png',accessories:'/accessories.png'};
function Art({category,image,tall=false}:{category:string;image?:string;tall?:boolean}){
  const src=image||categoryArt[category];
  return <div className={tall?'art tall':'art'}>{src?<Image src={src} alt="" fill sizes={tall?'(max-width: 700px) 100vw, 50vw':'(max-width: 700px) 50vw, 25vw'}/>:<Package aria-hidden/>}</div>;
}
function ProductCard({product}:{product:Product}){
  return <Link className="product-card" href={'/products/'+product.id}><Art category={product.category} image={product.image}/><span className="muted">{product.category}</span><h2>{product.name}</h2><p>{price(product.variants[0]?.price??0)}</p></Link>;
}
function FavoriteButton({id}:{id:string}){
  const client=useQueryClient();
  const account=useQuery({queryKey:['account'],queryFn:()=>api<Account>('/auth/me')});
  const customer=account.data?.role==='CUSTOMER'?account.data.id:undefined;
  const key=['favorites',customer,'product',id];
  const path='/favorites/'+id;
  const status=useQuery({queryKey:key,queryFn:()=>api<{saved:boolean}>(path),enabled:!!customer});
  const change=useMutation({
    mutationFn:(saved:boolean)=>api<void>(path,{method:saved?'DELETE':'PUT'}),
    onSuccess:(_,saved)=>{
      client.setQueryData(key,{saved:!saved});
      void client.invalidateQueries({queryKey:['favorites',customer,'list']});
    },
  });
  if(account.isLoading)return null;
  if(!account.data)return <p><Link href="/login?next=favorites">Sign in to save favorites</Link></p>;
  if(!customer)return null;
  const saved=status.data?.saved??false;
  return <div><button type="button" className="button secondary" aria-pressed={saved} disabled={!status.data||change.isPending} onClick={()=>change.mutate(saved)}>{saved?'Remove from favorites':'Save to favorites'}</button><Notice error={status.error??change.error}/></div>;
}
function Favorites(){
  const [page,setPage]=useState(0);
  const limit=12;
  const account=useQuery({queryKey:['account'],queryFn:()=>api<Account>('/auth/me')});
  const customer=account.data?.role==='CUSTOMER'?account.data.id:undefined;
  const result=useQuery({
    queryKey:['favorites',customer,'list',page],
    queryFn:()=>api<Product[]>(`/favorites?limit=${limit}&offset=${page*limit}`),
    enabled:!!customer,
  });
  return <section className="section"><h1>Favorites</h1>
    {account.isLoading?<Loading/>:!customer?<p><Link href="/login?next=favorites">Sign in with a customer account</Link> to see your favorites.</p>:<>
      <Notice error={result.error}/>
      {result.isLoading?<Loading/>:result.data?.length?<div className="grid">{result.data.map(product=><ProductCard key={product.id} product={product}/>)}</div>:!result.isError&&<p>No saved products on this page. <Link href="/products">Browse products</Link></p>}
      {(page>0||(result.data?.length??0)>=limit)&&<div className="filters">
        <button className="button secondary" disabled={page===0} onClick={()=>setPage(page-1)}>Previous</button>
        <span>Page {page+1}</span>
        <button className="button secondary" disabled={(result.data?.length??0)<limit} onClick={()=>setPage(page+1)}>Next</button>
      </div>}
    </>}
  </section>;
}
function Catalog({filters,home=false}:{filters:Filters;home?:boolean}){
  const [page,setPage]=useState(0);
  const limit=home?4:12;
  const query=new URLSearchParams({q:filters.q??'',category:filters.category??'',sort:filters.sort??'',limit:String(limit),offset:String(page*limit)});
  const result=useQuery({queryKey:['products',query.toString()],queryFn:()=>api<Product[]>('/products?'+query)});
  const categories=useQuery({queryKey:['categories'],queryFn:()=>api<Category[]>('/categories')});
  return <section className="section">
    <div className="section-title"><h1>{home?'Selected essentials':filters.q?`Results for “${filters.q}”`:'Shop the collection'}</h1>{home&&<Link href="/products">View collection</Link>}</div>
    {!home&&<form action="/products" className="filters"><input name="q" defaultValue={filters.q} aria-label="Search products" placeholder="Search products"/><select name="category" aria-label="Category" defaultValue={filters.category??''}><option value="">All categories</option>{categories.data?.map(c=><option key={c.slug} value={c.slug}>{c.name}</option>)}</select><select name="sort" aria-label="Sort" defaultValue={filters.sort??''}><option value="">Newest</option><option value="name">Name</option><option value="price">Price</option></select><button className="button">Apply</button></form>}
    <Notice error={result.error}/>
    {result.isLoading?<Loading/>:result.data?.length?<div className="grid">{result.data.map(product=><ProductCard key={product.id} product={product}/>)}</div>:!result.isError&&<p>No products found.</p>}
    {!home&&(page>0 || (result.data?.length??0)>=limit)&&<div className="filters"><button className="button secondary" disabled={page===0} onClick={()=>setPage(page-1)}>Previous</button><span>Page {page+1}</span><button className="button secondary" disabled={(result.data?.length??0)<limit} onClick={()=>setPage(page+1)}>Next</button></div>}
  </section>;
}
function Detail({id}:{id:string}){
  const result=useQuery({queryKey:['product',id],queryFn:()=>api<Product>('/products/'+id)});
  const [sku,setSku]=useState('');
  const [added,setAdded]=useState(false);
  const add=useCart(state=>state.add);
  const p=result.data;
  const variant=p?.variants.find(v=>v.sku===sku)??p?.variants[0];
  if(!p)return <section className="section">{result.isLoading?<Loading/>:<Notice error={result.error}/>}</section>;
  return <section className="section detail"><Art category={p.category} image={p.image} tall/><div><p className="muted">{p.category}</p><h1>{p.name}</h1><p>{p.description}</p><FavoriteButton id={p.id}/>{variant&&<><strong>{price(variant.price)}</strong><label className="variant">Variant<select value={variant.sku} onChange={e=>{setSku(e.target.value);setAdded(false)}}>{p.variants.map(v=><option key={v.sku} value={v.sku}>{v.label}</option>)}</select></label><button className="button" onClick={()=>{add({...variant,quantity:1,name:p.name});setAdded(true)}}>Add to bag</button>{added&&<p role="status">Added to your bag. <Link href="/cart">View bag</Link></p>}</>}</div></section>;
}
function Collections(){
  const result=useQuery({queryKey:['categories'],queryFn:()=>api<Category[]>('/categories')});
  return <section className="section"><h1>Collections</h1><Notice error={result.error}/>{result.isLoading?<Loading/>:<div className="grid">{result.data?.map(c=><Link key={c.slug} href={'/products?category='+c.slug}><Art category={c.slug}/><h2>{c.name}</h2></Link>)}</div>}</section>;
}
function Cart({checkout=false}:{checkout?:boolean}){
  const {lines,set,clear}=useCart();
  const router=useRouter();
  const account=useQuery({queryKey:['account'],queryFn:()=>api<Account>('/auth/me'),enabled:checkout});
  const [scenario,setScenario]=useState('success');
  const attempt=useRef({fingerprint:'',key:''});
  const action=useMutation({mutationFn:async()=>{
    const body=JSON.stringify({scenario,items:lines.map(({sku,quantity})=>({sku,quantity}))});
    if(attempt.current.fingerprint!==body)attempt.current={fingerprint:body,key:crypto.randomUUID()};
    return api<{id:string}>('/orders',{method:'POST',headers:{'Idempotency-Key':attempt.current.key},body});
  },onSuccess:({id})=>{clear();router.push('/confirmation/'+id)}});
  return <section className="section"><h1>{checkout?'Checkout':'Shopping bag'}</h1>{lines.length===0?<div className="empty"><ShoppingBag/><p>Your bag is empty.</p><Link className="button" href="/products">Explore products</Link></div>:<div className="detail"><div>{lines.map(line=><div className="line" key={line.sku}><div><strong>{line.name}</strong><p className="muted">{line.label} · {price(line.price)}</p></div><label>Quantity<input type="number" min="1" max="99" value={line.quantity} onChange={e=>set(line.sku,Number(e.target.value)||1)}/></label><button className="text-button" onClick={()=>set(line.sku,0)}>Remove</button></div>)}</div><aside className="summary"><h2>Order summary</h2><p>Subtotal <strong>{price(lines.reduce((sum,line)=>sum+line.quantity*line.price,0))}</strong></p>{!checkout?<Link className="button" href="/checkout">Checkout</Link>:account.isLoading?<Loading/>:account.data?.role!=='CUSTOMER'?<Link className="button" href="/login?next=checkout">Sign in as a customer</Link>:<form className="form" onSubmit={e=>{e.preventDefault();action.mutate()}}><label>Simulated payment<select value={scenario} onChange={e=>setScenario(e.target.value)}><option value="success">Approve payment</option><option value="failure">Decline payment</option><option value="timeout">Time out</option></select></label><Notice error={action.error}/><button className="button" disabled={action.isPending}>Place order</button></form>}</aside></div>}</section>;
}
function Orders({id,confirmation=false}:{id?:string;confirmation?:boolean}){
  const cache=useQueryClient();
  const list=useQuery({queryKey:['orders'],queryFn:()=>api<Order[]>('/orders'),enabled:!id});
  const detail=useQuery({queryKey:['order',id],queryFn:()=>api<Order>('/orders/'+id),enabled:!!id,refetchInterval:query=>{
    const state=query.state.data?.status;
    return state&&['PENDING','STOCK_RESERVED','PAYMENT_PENDING','PAID'].includes(state)?1000:false;
  }});
  const cancel=useMutation({mutationFn:()=>api('/orders/'+id+'/cancel',{method:'POST'}),onSuccess:()=>{void cache.invalidateQueries({queryKey:['order',id]});void cache.invalidateQueries({queryKey:['orders']})}});
  const order=detail.data;
  return <section className="section"><h1>{confirmation?'Order received':id?'Order details':'My orders'}</h1><Notice error={list.error??detail.error??cancel.error}/>{(id?detail.isLoading:list.isLoading)&&<Loading/>}{order&&<div className="summary"><p><strong>{order.status.replaceAll('_',' ')}</strong></p><p className="muted">{order.id}</p>{order.items.map(item=><div className="line" key={item.sku}><span>{item.name} × {item.quantity}</span><strong>{price(item.price*item.quantity)}</strong></div>)}<p>Total <strong>{price(order.total)}</strong></p>{order.status==='CONFIRMED'&&<button className="button secondary" disabled={cancel.isPending} onClick={()=>cancel.mutate()}>Cancel order</button>}</div>}{list.data?.map(order=><Link href={'/orders/'+order.id} className="line" key={order.id}><span>{order.id.slice(0,8)}</span><span>{order.status}</span><strong>{price(order.total)}</strong></Link>)}{list.data?.length===0&&<p>No orders yet.</p>}</section>;
}
function AccountPage(){
  const cache=useQueryClient();
  const router=useRouter();
  const account=useQuery({queryKey:['account'],queryFn:()=>api<Account>('/auth/me')});
  const logout=useMutation({mutationFn:()=>api('/auth/logout',{method:'POST'}),onSuccess:()=>{cache.clear();router.push('/login')}});
  const change=useMutation({mutationFn:(body:FormData)=>api('/auth/password',{method:'POST',body:JSON.stringify(Object.fromEntries(body))}),onSuccess:()=>{cache.clear();router.push('/login')}});
  return <section className="section narrow"><h1>My account</h1>{account.isLoading?<Loading/>:!account.data?<Link className="button" href="/login">Sign in</Link>:<><p>{account.data.email}</p><Link href="/orders">My orders</Link><form className="form" onSubmit={e=>{e.preventDefault();change.mutate(new FormData(e.currentTarget))}}><h2>Change password</h2><label>Current password<input name="current" type="password" autoComplete="current-password" required/></label><label>New password<input name="next" type="password" autoComplete="new-password" required minLength={12}/></label><button className="button" disabled={change.isPending}>Update password</button></form><button className="button secondary" onClick={()=>logout.mutate()}>Sign out</button><Notice error={logout.error??change.error}/></>}</section>;
}
export default function Storefront({section,id,filters}:{section:string;id?:string;filters:Filters&{next?:string}}){
  const count=useCart(state=>state.lines.reduce((n,i)=>n+i.quantity,0));
  useEffect(()=>{void useCart.persist?.rehydrate()},[]);
  let body;
  switch(section){
    case 'home':body=<><section className="hero"><div className="hero-copy"><p className="eyebrow">THE EVERYDAY COLLECTION</p><h1>Everyday<br/>objects.<br/><em>Better chosen.</em></h1><p>Explore thoughtful pieces for the spaces you live in and the days you spend on the move.</p><Link href="/products" className="button">Shop the collection</Link></div><Art category="home" tall/></section><Catalog filters={{}} home/></>;break;
    case 'products':body=id?<Detail key={id} id={id}/>:<Catalog key={JSON.stringify(filters)} filters={filters}/>;break;
    case 'categories':body=<Collections/>;break;
    case 'favorites':body=<Favorites/>;break;
    case 'cart':body=<Cart/>;break;
    case 'checkout':body=<Cart checkout/>;break;
    case 'confirmation':case 'orders':body=<Orders id={id} confirmation={section==='confirmation'}/>;break;
    case 'account':body=<AccountPage/>;break;
    case 'register':case 'login':body=<section className="section narrow"><h1>{section==='register'?'Create account':'Sign in'}</h1><AuthForm register={section==='register'} destination={filters.next==='checkout'?'/checkout':filters.next==='favorites'?'/favorites':'/account'}/><Link href={section==='register'?'/login':'/register'}>{section==='register'?'Already registered? Sign in':'New here? Create an account'}</Link></section>;break;
    default:body=<section className="section"><h1>Page unavailable</h1><Link href="/">Return to storefront</Link></section>;
  }
  return <><header><div className="navigation"><Link className="wordmark" href="/">CommerceHub<span>.</span></Link><nav aria-label="Shop"><Link href="/products">Shop</Link><Link href="/categories">Collections</Link></nav><div className="tools"><Link href="/products" aria-label="Search"><Search size={20}/></Link><Link href="/favorites" aria-label="Favorites"><Heart size={20}/></Link><Link href="/account" aria-label="Account"><UserRound size={20}/></Link><Link href="/cart" aria-label={`Shopping bag, ${count} items`}><ShoppingBag size={20}/><span>{count}</span></Link></div></div></header><main>{body}</main><footer><Link className="wordmark" href="/">CommerceHub<span>.</span></Link><nav><Link href="/products">Shop</Link><Link href="/orders">Orders</Link><Link href="/account">Account</Link></nav></footer></>;
}
