'use client';

import {QueryClient,QueryClientProvider} from '@tanstack/react-query';
import {useState,type ReactNode} from 'react';

export type Account={id:string;email:string;role:'ADMIN'|'SELLER'|'CUSTOMER'};
export type Variant={sku:string;label:string;price:number};
export type Product={id:string;seller:string;name:string;description:string;category:string;image:string;active:boolean;variants:Variant[]};
export type Order={id:string;status:string;total:number;createdAt:string;items:{sku:string;name:string;quantity:number;price:number}[]};
export type Category={slug:string;name:string};
export type Stock={sku:string;available:number};
export type Payment={orderId:string;amount:number;status:string};
export const money=new Intl.NumberFormat('en-US',{style:'currency',currency:'USD'});
export const price=(cents:number)=>money.format(cents/100);

let renewal:Promise<Response>|undefined;
export async function api<T>(path:string,options:RequestInit={},retry=true):Promise<T>{
  const headers=new Headers(options.headers);
  if(options.method && options.method!=='GET'){
    headers.set('X-Commerce-Action','1');
    if(options.body) headers.set('Content-Type','application/json');
  }
  const response=await fetch('/api/v1'+path,{...options,headers,cache:'no-store'});
  if(response.status===401 && retry && !path.startsWith('/auth/login') && path!=='/auth/password'){
    renewal??=fetch('/api/v1/auth/refresh',{method:'POST',headers:{'X-Commerce-Action':'1'}}).finally(()=>{renewal=undefined});
    if((await renewal).ok)return api(path,options,false);
  }
  if(!response.ok){
    const result=await response.json().catch(()=>({error:'Request could not be completed'}));
    throw new Error(result.error ?? 'Request could not be completed');
  }
  return response.status===204 ? undefined as T : response.json();
}
export function Providers({children}:{children:ReactNode}){
  const [client]=useState(()=>new QueryClient({defaultOptions:{queries:{retry:false,staleTime:15_000}}}));
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
}
export function Notice({error}:{error?:Error|null}){
  return error?<p role="alert" className="notice">{error.message}</p>:null;
}
export function Loading(){
  return <div className="skeleton" role="status" aria-label="Loading"/>;
}
