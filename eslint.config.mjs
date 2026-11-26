import core from 'eslint-config-next/core-web-vitals';
import ts from 'eslint-config-next/typescript';
export default [...core,...ts,{rules:{'@next/next/no-html-link-for-pages':'off'}},{ignores:['**/.next/**','**/next-env.d.ts']}];
