import type {Metadata} from 'next';
import {Providers} from '../../../packages/ui/client';
import './style.css';
export const metadata:Metadata={title:'CommerceHub | Operations',description:'Manage catalog, inventory and orders.'};
export default function Layout({children}:{children:React.ReactNode}){
 return <html lang="en"><body><Providers>{children}</Providers></body></html>;
}
