'use client';

import {z} from 'zod';
import {useForm} from 'react-hook-form';
import {useMutation,useQueryClient} from '@tanstack/react-query';
import {api,Notice,type Account} from './client';
import {useRouter} from 'next/navigation';

export const registration=z.object({email:z.email(),password:z.string().min(12).max(72)});
export function AuthForm({register=false,destination='/account'}:{register?:boolean;destination?:string}){
  const router=useRouter();
  const cache=useQueryClient();
  const {register:field,handleSubmit,setError,formState:{errors}}=useForm<z.infer<typeof registration>>();
  const action=useMutation({mutationFn:async (data:z.infer<typeof registration>)=>{
    const body=JSON.stringify(data);
    if(register)await api('/auth/register',{method:'POST',body});
    return api<Account>('/auth/login',{method:'POST',body});
  },onSuccess:user=>{cache.clear();cache.setQueryData(['account'],user);router.push(destination)}});
  return <form className="form" onSubmit={handleSubmit(data=>{
    const validated=registration.safeParse(data);
    if(validated.success){action.mutate(validated.data);return}
    for(const issue of validated.error.issues){
      const field=issue.path[0];
      if(field==='email'||field==='password')setError(field,{message:issue.message});
    }
  })}>
    <label>Email<input type="email" autoComplete="email" {...field('email')}/>{errors.email&&<span role="alert">{errors.email.message}</span>}</label>
    <label>Password<input type="password" autoComplete={register?'new-password':'current-password'} {...field('password')}/>{errors.password&&<span role="alert">{errors.password.message}</span>}</label>
    <Notice error={action.error}/>
    <button className="button" disabled={action.isPending}>{register?'Create account':'Sign in'}</button>
  </form>;
}
