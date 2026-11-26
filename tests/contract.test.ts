// @vitest-environment node
import {readFileSync} from 'node:fs';
import {resolve} from 'node:path';
import SwaggerParser from '@apidevtools/swagger-parser';
import {expect,it} from 'vitest';

it('validates the versioned OpenAPI contract and operation identifiers',async()=>{
  const file=resolve('packages/contracts/openapi.json');
  const contract=await SwaggerParser.validate(file);
  expect('openapi' in contract && contract.openapi).toBe('3.1.0');
  const operations=Object.values(contract.paths).flatMap(path=>Object.values(path??{}))
    .filter(operation=>Boolean(operation?.operationId))
    .map(operation=>operation.operationId);
  expect(new Set(operations).size).toBe(operations.length);
  const raw=JSON.parse(readFileSync(file,'utf8'));
  expect(raw.paths['/orders'].post.parameters).toContainEqual(expect.objectContaining({name:'Idempotency-Key',required:true}));
});
