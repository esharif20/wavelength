const {chromium}=require('/Users/eshansharif/dev/projects/wavelength/web/node_modules/playwright-core');
const out=__dirname;
(async()=>{
const b=await chromium.launch({channel:'chrome'});
for (const scheme of ['light','dark']) {
  const ctx=await b.newContext({viewport:{width:1512,height:982},colorScheme:scheme,recordVideo:scheme==='dark'?{dir:out+'/video',size:{width:1512,height:982}}:undefined});
  const pg=await ctx.newPage();
  await pg.goto('http://localhost:5311/?jobs=sample#/jobs');
  await pg.waitForTimeout(1500);
  const id=await pg.evaluate(async()=>{const m=await import('/src/lib/jobsample.ts');const e=Object.entries(m.SAMPLE_TAILORINGS).find(([,x])=>x.status==='ready'&&x.bullets.some(b=>b.ladder.some(l=>!l.guard.ok||!l.guard.claim_ok)));return e[0];});
  await pg.evaluate(()=>localStorage.clear());
  await pg.goto('http://localhost:5311/?jobs=sample#/tailor/'+id);
  await pg.getByRole('button',{name:'Tailor CV'}).click(); await pg.getByRole('button',{name:/^Download tailored CV/}).waitFor();
  await pg.waitForTimeout(800);
  await pg.screenshot({path:`${out}/${scheme}1512-1-open.png`});
  await pg.keyboard.press('j'); await pg.waitForTimeout(300);
  await pg.keyboard.press('y'); await pg.waitForTimeout(400);
  await pg.screenshot({path:`${out}/${scheme}1512-2-kept.png`});
  await pg.getByRole('button',{name:'Recruiter skim'}).click(); await pg.waitForTimeout(400);
  await pg.screenshot({path:`${out}/${scheme}1512-3-skim.png`});
  await pg.getByRole('button',{name:'Recruiter skim'}).click();
  if (scheme==='dark') {
    await pg.evaluate(async()=>{});
    await pg.locator('.tv3-chip').first().click(); await pg.waitForTimeout(1500);
    await pg.screenshot({path:`${out}/${scheme}1512-4-steered.png`});
    await pg.keyboard.press('Escape'); await pg.waitForTimeout(500);
    await pg.getByRole('button',{name:/^Keep all/}).click(); await pg.waitForTimeout(700);
    await pg.screenshot({path:`${out}/${scheme}1512-5-keepall.png`});
  }
  await ctx.close();
}
await b.close();
})().catch(e=>{console.error(e);process.exit(1)});
