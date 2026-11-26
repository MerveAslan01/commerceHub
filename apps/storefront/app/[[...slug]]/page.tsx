import Storefront from '../storefront';
export default async function Page({params,searchParams}:{
  params:Promise<{slug?:string[]}>;
  searchParams:Promise<{q?:string;category?:string;sort?:string;next?:string}>;
}){
  const [{slug},filters]=await Promise.all([params,searchParams]);
  return <Storefront section={slug?.[0]??'home'} id={slug?.[1]} filters={filters}/>;
}
