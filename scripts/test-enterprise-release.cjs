const {chromium}=require('../apps/web/node_modules/@playwright/test');
const fs=require('node:fs');const path=require('node:path');const assert=require('node:assert/strict');
(async()=>{
 const root=path.resolve(process.argv[2]);const secrets=JSON.parse(fs.readFileSync(path.join(root,'data/credentials.private.json'),'utf8'));
 const browser=await chromium.launch({headless:true});
 try{
  const context=await browser.newContext({ignoreHTTPSErrors:true});const page=await context.newPage();const origin='https://localhost:18443';
  await page.goto(origin+'/console/assets');await page.waitForURL(/\/identity\/realms\/cryol\//);
  await page.locator('#username').fill('admin');await page.locator('#password').fill(secrets.USER_PASSWORD);await page.locator('#kc-login').click();
  await page.waitForURL(/\/console\/assets/);await page.getByRole('heading',{name:'Asset registry',exact:true}).waitFor();
  async function api(route,method='GET',data){const response=await context.request.fetch(origin+'/api/v1'+route,{method,data});if(!response.ok())throw new Error(method+' '+route+' failed: '+response.status());return response.json()}
  assert.equal((await api('/auth/me')).username,'admin');
  const denied=await context.request.post(origin+'/api/v1/auth/login',{data:{username:'admin',password:secrets.RECOVERY_PASSWORD}});assert.equal(denied.status(),403);
  await api('/classification-categories','POST',{code:'validation',label:'Validation'});
  await api('/classification-options','POST',{category:'validation',value:'release',label:'Release check'});
  const serial='CI-'+Date.now();const asset=await api('/assets','POST',{name:'Enterprise validation laptop',serial,tags:['validation:release','type:laptop']});
  let indexed=false;
  for(let i=0;i<60;i++){const results=await api('/search?q='+encodeURIComponent(serial));if(results.source==='opensearch'&&results.items.some(item=>item.key===asset.id)){indexed=true;break;}await new Promise(resolve=>setTimeout(resolve,2000))}
  assert.ok(indexed,'RabbitMQ worker did not deliver the asset search document');
  await page.getByRole('button',{name:'Search inventory',exact:true}).click();await page.getByRole('textbox',{name:'Inventory search query'}).fill(serial);
  await page.getByRole('button',{name:/Enterprise validation laptop/}).waitFor();
  console.log('PASS: enterprise Keycloak redirect, restricted login, dynamic classifications, asset creation, RabbitMQ delivery, OpenSearch indexing and search UI.');
 }finally{await browser.close();}
})().catch(error=>{console.error(error.message);process.exitCode=1});
