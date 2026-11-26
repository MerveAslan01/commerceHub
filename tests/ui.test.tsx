import {afterEach,describe,expect,it,vi} from 'vitest';
import {cleanup,fireEvent,render,screen} from '@testing-library/react';
import {AuthForm,registration} from '../packages/ui/auth';
import {Providers} from '../packages/ui/client';
import {useCart} from '../apps/storefront/app/cart';

const storage=new Map<string,{state:Pick<ReturnType<typeof useCart.getState>,'lines'>;version?:number}>();
useCart.persist.setOptions({storage:{
 getItem:name=>storage.get(name)??null,
 setItem:(name,value)=>{storage.set(name,value)},
 removeItem:name=>{storage.delete(name)},
}});
vi.mock('next/navigation',()=>({useRouter:()=>({push:vi.fn()})}));
afterEach(()=>{cleanup();useCart.getState().clear()});
describe('storefront',()=>{
 it('renders accessible registration fields and validates invalid input',async()=>{
   render(<Providers><AuthForm register/></Providers>);
   expect(screen.getByLabelText('Email')).toBeTruthy();
   fireEvent.change(screen.getByLabelText('Email'),{target:{value:'demo@example.com'}});
   fireEvent.change(screen.getByLabelText('Password'),{target:{value:'short'}});
   fireEvent.click(screen.getByRole('button',{name:'Create account'}));
   expect((await screen.findByRole('alert')).textContent).toMatch(/12/);
   expect(registration.safeParse({email:'demo@example.com',password:'a-test-password'}).success).toBe(true);
 });
 it('merges variants, caps quantities and removes empty lines',()=>{
   const line={sku:'A-01',name:'Test item',label:'Standard',price:2499,quantity:1};
   useCart.getState().add(line);
   useCart.getState().add({...line,quantity:99});
   expect(useCart.getState().lines).toEqual([{...line,quantity:99}]);
   useCart.getState().set(line.sku,0);
   expect(useCart.getState().lines).toEqual([]);
 });
});
