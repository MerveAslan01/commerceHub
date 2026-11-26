import Admin from '../admin';
export default async function Page({params}:{params:Promise<{slug?:string[]}>}){
 const {slug}=await params;
 return <Admin section={slug?.[0]??'dashboard'} id={slug?.[1]}/>;
}
