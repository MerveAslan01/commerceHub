import {create} from 'zustand';
import {createJSONStorage,persist} from 'zustand/middleware';
export type Line={sku:string;name:string;label:string;price:number;quantity:number};
export const useCart=create<{lines:Line[];add:(line:Line)=>void;set:(sku:string,quantity:number)=>void;clear:()=>void}>()(
  persist((update)=>({
    lines:[],
    add:line=>update(({lines})=>{
      const existing=lines.find(item=>item.sku===line.sku);
      return {lines:existing?lines.map(item=>item.sku===line.sku?{...line,quantity:Math.min(99,item.quantity+line.quantity)}:item):[...lines,line]};
    }),
    set:(sku,quantity)=>update(({lines})=>({lines:lines.map(line=>line.sku===sku?{...line,quantity:Math.max(0,Math.min(99,quantity))}:line).filter(line=>line.quantity>0)})),
    clear:()=>update({lines:[]}),
  }),{name:'commercehub-cart',skipHydration:true,storage:createJSONStorage(()=>window.localStorage)}),
);
