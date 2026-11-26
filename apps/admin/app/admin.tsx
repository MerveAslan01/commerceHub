'use client';

import {useState,type FormEvent} from 'react';
import Link from 'next/link';
import {useRouter} from 'next/navigation';
import {useMutation,useQuery,useQueryClient} from '@tanstack/react-query';
import {BarChart3,Box,ClipboardList,CreditCard,Home,Layers,Settings,Users,Sun,Moon} from 'lucide-react';
import {api,Loading,Notice,price,type Account,type Category,type Order,type Payment,type Product,type Stock,type Variant} from '../../../packages/ui/client';
import {AuthForm} from '../../../packages/ui/auth';

const navigation=[
 ['Dashboard','/',Home],['Products','/products',Box],['Inventory','/inventory',Layers],
 ['Orders','/orders',ClipboardList],['Customers','/customers',Users],['Payments','/payments',CreditCard],
 ['Analytics','/analytics',BarChart3],['Settings','/settings',Settings],
] as const;
const adminOnly=['Customers','Payments'];
const pageSize=15;
function Paging({page,length,onChange}:{page:number;length:number;onChange:(page:number)=>void}){
 return <div className="paging"><button disabled={page===0} onClick={()=>onChange(page-1)}>Previous</button><span>Page {page+1}</span><button disabled={length<pageSize} onClick={()=>onChange(page+1)}>Next</button></div>;
}
function Table({heads,children}:{heads:string[];children:React.ReactNode}){
 return <div className="table"><table><thead><tr>{heads.map(head=><th key={head} scope="col">{head}</th>)}</tr></thead><tbody>{children}</tbody></table></div>;
}
const params=(page:number)=>`limit=${pageSize}&offset=${page*pageSize}`;
function Status({value}:{value:string}){return <span className={'status '+value.toLowerCase()}>{value.replaceAll('_',' ')}</span>}

function Products(){
 const [page,setPage]=useState(0);
 const [q,setQ]=useState('');
 const result=useQuery({queryKey:['products',page,q],queryFn:()=>api<Product[]>('/manage/products?'+params(page)+'&q='+encodeURIComponent(q))});
 return <><div className="actions"><input placeholder="Search products" aria-label="Search products" value={q} onChange={e=>{setQ(e.target.value);setPage(0)}}/><Link className="button" href="/products/new">Add product</Link></div><Notice error={result.error}/>{result.isLoading?<Loading/>:<Table heads={['Product','Category','Price','Status','Action']}>{result.data?.map(p=><tr key={p.id}><td><strong>{p.name}</strong><small>{p.variants.map(v=>v.sku).join(', ')}</small></td><td>{p.category}</td><td>{price(p.variants[0]?.price??0)}</td><td><Status value={p.active?'ACTIVE':'INACTIVE'}/></td><td><Link href={'/products/'+p.id}>Edit</Link></td></tr>)}</Table>}{result.data?.length===0&&<p>No products found.</p>}<Paging page={page} length={result.data?.length??0} onChange={setPage}/></>;
}
function ProductEditor({id}:{id:string}){
 const existing=useQuery({queryKey:['managed-product',id],queryFn:()=>api<Product>('/manage/products/'+id),enabled:id!=='new'});
 if(existing.isLoading)return <Loading/>;
 if(existing.error)return <Notice error={existing.error}/>;
 return <ProductForm product={existing.data}/>;
}
function ProductForm({product}:{product?:Product}){
 const cache=useQueryClient();
 const router=useRouter();
 const [variants,setVariants]=useState<Variant[]>(product?.variants??[{sku:'',label:'Standard',price:0}]);
 const categories=useQuery({queryKey:['categories'],queryFn:()=>api<Category[]>('/categories')});
 const action=useMutation({mutationFn:(event:FormData)=>api<Product>('/manage/products'+(product?'/'+product.id:''),{method:product?'PUT':'POST',body:JSON.stringify({...Object.fromEntries(event),active:event.has('active'),variants})}),onSuccess:()=>{
  void cache.invalidateQueries({queryKey:['products']});void cache.invalidateQueries({queryKey:['managed-product']});router.push('/products');
 }});
 function variant(index:number,change:Partial<Variant>){setVariants(items=>items.map((item,i)=>i===index?{...item,...change}:item))}
 return <form className="panel form" onSubmit={e=>{e.preventDefault();action.mutate(new FormData(e.currentTarget))}}>
  <label>Product name<input name="name" required maxLength={150} defaultValue={product?.name}/></label>
  <label>Collection<select name="category" required defaultValue={product?.category??''}><option value="">Select a collection</option>{categories.data?.map(c=><option key={c.slug} value={c.slug}>{c.name}</option>)}</select></label>
  <label>Description<textarea name="description" rows={4} defaultValue={product?.description}/></label>
  <label>Image path<input name="image" defaultValue={product?.image} placeholder="/home.png"/></label>
  <label className="check"><input name="active" type="checkbox" defaultChecked={product?.active??true}/> Active in storefront</label>
  <h2>Variants</h2>
  {variants.map((v,i)=><div className="fields" key={i}><label>SKU<input required value={v.sku} readOnly={Boolean(product?.variants[i])} onChange={e=>variant(i,{sku:e.target.value})}/></label><label>Label<input required value={v.label} onChange={e=>variant(i,{label:e.target.value})}/></label><label>Price in cents<input type="number" min={1} max={100000000} required value={v.price||''} onChange={e=>variant(i,{price:Number(e.target.value)})}/></label></div>)}
  <div className="actions"><button type="button" disabled={variants.length>=20} onClick={()=>setVariants([...variants,{sku:'',label:'',price:0}])}>Add variant</button><button className="button" disabled={action.isPending}>Save product</button></div><Notice error={action.error??categories.error}/>
 </form>;
}
function Inventory(){
 const cache=useQueryClient();
 const [page,setPage]=useState(0);
 const result=useQuery({queryKey:['inventory',page],queryFn:()=>api<Stock[]>('/inventory?'+params(page))});
 const action=useMutation({mutationFn:({sku,available}:Stock)=>api('/inventory/'+sku,{method:'PUT',body:JSON.stringify({available})}),onSuccess:()=>{void cache.invalidateQueries({queryKey:['inventory']})}});
 function submit(event:FormEvent<HTMLFormElement>,sku:string){event.preventDefault();action.mutate({sku,available:Number(new FormData(event.currentTarget).get('available'))})}
 return <><Notice error={result.error??action.error}/>{action.isSuccess&&<p role="status">Stock updated.</p>}{result.isLoading?<Loading/>:<Table heads={['SKU','Available','Adjust stock']}>{result.data?.map(stock=><tr key={stock.sku}><td>{stock.sku}</td><td>{stock.available}</td><td><form className="inline" onSubmit={e=>submit(e,stock.sku)}><input aria-label={'Available for '+stock.sku} name="available" type="number" min={0} required defaultValue={stock.available}/><button disabled={action.isPending}>Save</button></form></td></tr>)}</Table>}{result.data?.length===0&&<p>No inventory records.</p>}<Paging page={page} length={result.data?.length??0} onChange={setPage}/></>;
}
function Orders({id,user}:{id?:string;user:Account}){
 const cache=useQueryClient();
 const [page,setPage]=useState(0);
 const result=useQuery({queryKey:['orders',page],queryFn:()=>api<Order[]>('/orders?'+params(page)),enabled:!id});
 const detail=useQuery({queryKey:['order',id],queryFn:()=>api<Order>('/orders/'+id),enabled:!!id});
 const update=useMutation({mutationFn:(action:string)=>api('/orders/'+id+'/'+action,{method:'POST'}),onSuccess:()=>{void cache.invalidateQueries({queryKey:['order',id]});void cache.invalidateQueries({queryKey:['orders']})}});
 if(id)return <><Notice error={detail.error??update.error}/>{detail.isLoading&&<Loading/>}{detail.data&&<div className="panel"><p>{detail.data.id}</p><p><Status value={detail.data.status}/></p><Table heads={['Item','SKU','Quantity','Unit price']}>{detail.data.items.map(i=><tr key={i.sku}><td>{i.name}</td><td>{i.sku}</td><td>{i.quantity}</td><td>{price(i.price)}</td></tr>)}</Table><p>Total <strong>{price(detail.data.total)}</strong></p>{detail.data.status==='CONFIRMED'&&<div className="inline"><button className="button" disabled={update.isPending} onClick={()=>update.mutate('complete')}>Complete order</button>{user.role==='ADMIN'&&<button disabled={update.isPending} onClick={()=>update.mutate('cancel')}>Cancel order</button>}</div>}</div>}</>;
 return <><Notice error={result.error}/>{result.isLoading?<Loading/>:<Table heads={['Order','Status','Total']}>{result.data?.map(order=><tr key={order.id}><td><Link href={'/orders/'+order.id}>{order.id.slice(0,8)}</Link></td><td><Status value={order.status}/></td><td>{price(order.total)}</td></tr>)}</Table>}{result.data?.length===0&&<p>No orders yet.</p>}<Paging page={page} length={result.data?.length??0} onChange={setPage}/></>;
}
function Records({kind}:{kind:'customers'|'payments'}){
 const [page,setPage]=useState(0);
 const result=useQuery({queryKey:[kind,page],queryFn:()=>api<(Account|Payment)[]>((kind==='customers'?'/auth/customers':'/payments')+'?'+params(page))});
 return <><Notice error={result.error}/>{result.isLoading?<Loading/>:<Table heads={kind==='payments'?['Order','Amount','Status']:['Email','Role']}>{result.data?.map(row=>'orderId' in row?<tr key={row.orderId}><td><Link href={'/orders/'+row.orderId}>{row.orderId.slice(0,8)}</Link></td><td>{price(row.amount)}</td><td><Status value={row.status}/></td></tr>:<tr key={row.id}><td>{row.email}</td><td>{row.role}</td></tr>)}</Table>}{result.data?.length===0&&<p>No records yet.</p>}<Paging page={page} length={result.data?.length??0} onChange={setPage}/></>;
}
function Overview(){
 const result=useQuery({queryKey:['overview'],queryFn:()=>api<Order[]>('/orders?limit=100')});
 if(result.isLoading)return <Loading/>;
 if(result.error)return <Notice error={result.error}/>;
 const orders=result.data??[];
 const completed=orders.filter(o=>['CONFIRMED','COMPLETED'].includes(o.status));
 const revenue=completed.reduce((sum,o)=>sum+o.total,0);
 const counts=Object.entries(orders.reduce<Record<string,number>>((out,order)=>({...out,[order.status]:(out[order.status]??0)+1}),{}));
 return <><p className="muted">Up to 100 most recent orders</p><div className="cards">{[['Orders',orders.length],['Confirmed or completed',completed.length],['Confirmed order value',price(revenue)]].map(([label,value])=><div className="panel kpi" key={label}><p>{label}</p><strong>{value}</strong></div>)}</div><div className="panel"><h2>Orders by status</h2>{counts.length?counts.map(([status,count])=><div className="bar" key={status}><Status value={status}/><meter min={0} max={Math.max(1,orders.length)} value={count}/><span>{count}</span></div>):<p>No orders yet.</p>}</div></>;
}
function AdminSettings({user}:{user:Account}){
 const cache=useQueryClient();
 const router=useRouter();
 const logout=useMutation({mutationFn:()=>api('/auth/logout',{method:'POST'}),onSuccess:()=>{cache.clear();router.push('/login')}});
 const [slug,setSlug]=useState('');
 const [name,setName]=useState('');
 const category=useMutation({mutationFn:()=>api('/categories/'+slug,{method:'PUT',body:JSON.stringify({name})}),onSuccess:()=>{setSlug('');setName('');void cache.invalidateQueries({queryKey:['categories']})}});
 return <><div className="panel"><h2>Account</h2><p>{user.email}</p><button onClick={()=>logout.mutate()}>Sign out</button><Notice error={logout.error}/></div>{user.role==='ADMIN'&&<form className="panel form" onSubmit={e=>{e.preventDefault();category.mutate()}}><h2>Collections</h2><label>Slug<input required pattern="[a-z0-9][a-z0-9\-]{0,63}" value={slug} onChange={e=>setSlug(e.target.value)}/></label><label>Name<input required value={name} onChange={e=>setName(e.target.value)}/></label><button className="button" disabled={category.isPending}>Save collection</button>{category.isSuccess&&<p role="status">Collection saved.</p>}<Notice error={category.error}/></form>}</>;
}
export default function Admin({section,id}:{section:string;id?:string}){
 const account=useQuery({queryKey:['account'],queryFn:()=>api<Account>('/auth/me'),enabled:section!=='login'});
 const [dark,setDark]=useState(false);
 if(section==='login')return <main className="signin"><div className="panel"><Link className="brand" href="/">CommerceHub<span>.</span></Link><h1>Sign in to Operations</h1><AuthForm destination="/"/></div></main>;
 if(account.isLoading)return <main className="signin"><Loading/></main>;
 const user=account.data;
 if(!user || user.role==='CUSTOMER')return <main className="signin"><div className="panel"><h1>Operations access</h1><p>A seller or administrator account is required.</p><Link className="button" href="/login">Sign in</Link></div></main>;
 const tabs=navigation.filter(([label])=>user.role==='ADMIN'||!adminOnly.includes(label));
 const tab=tabs.find(([,href])=>href===(section==='dashboard'?'/':'/'+section));
 const title=section==='products'&&id?(id==='new'?'Add product':'Edit product'):section==='orders'&&id?'Order details':tab?.[0]??'Access unavailable';
 let body;
 switch(section){
  case 'dashboard':case 'analytics':body=<Overview/>;break;
  case 'products':body=id?<ProductEditor key={id} id={id}/>:<Products/>;break;
  case 'inventory':body=<Inventory/>;break;
  case 'orders':body=<Orders key={id} id={id} user={user}/>;break;
  case 'customers':case 'payments':body=user.role==='ADMIN'?<Records key={section} kind={section}/>:null;break;
  case 'settings':body=<AdminSettings user={user}/>;break;
 }
 return <div className="shell" data-theme={dark?'dark':'light'}><aside className="sidebar"><Link className="brand" href="/">CommerceHub<span>.</span></Link><nav aria-label="Operations">{tabs.map(([label,href,Icon])=><Link key={href} href={href} aria-current={tab?.[1]===href?'page':undefined}><Icon size={19}/>{label}</Link>)}</nav></aside><div className="workspace"><header><span>Operations</span><div className="inline"><span className="user">{user.email}</span><button onClick={()=>setDark(!dark)} aria-label={dark?'Use light theme':'Use dark theme'}>{dark?<Sun size={19}/>:<Moon size={19}/>}</button></div></header><main><h1>{title}</h1>{body??<p>This page is unavailable for your account.</p>}</main></div></div>;
}
