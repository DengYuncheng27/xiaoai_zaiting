import assert from 'node:assert/strict'

// Use a second browser context so a remembered admin login cannot mask a
// broken first visit. The caller owns a loopback-only test household.
export async function checkGuestAccess(browser,admin,origin,root){
 const guest=await browser.newPage({viewport:{width:360,height:740},locale:'zh-CN',reducedMotion:'reduce',serviceWorkers:'block'})
 const errors=[]
 guest.on('pageerror',err=>errors.push(err.message))
 guest.setDefaultTimeout(6000)
 await guest.route('**/*',route=>new URL(route.request().url()).origin===origin?route.continue():route.abort())
 const settings=p=>p.locator('.account[data-do=settings]')
 const toggle=admin.getByRole('switch',{name:'免登录使用'})
 const switchAccess=async()=>{
  await toggle.focus()
  await admin.keyboard.press('Space')
  await admin.locator('#guest-access:enabled').waitFor()
 }
 try{
  await guest.goto(origin)
  await guest.locator('.welcome form').waitFor()
  await settings(admin).click()
  assert.equal(await toggle.isChecked(),false)
  await admin.route(origin+'/api/guest-access',r=>r.fulfill({status:500,json:{error:'模拟保存失败'}}),{times:1})
  await switchAccess()
  assert.equal(await toggle.isChecked(),false)
  await admin.getByText('模拟保存失败').waitFor()
  await admin.locator('#sheet .close').click()
  await settings(admin).click()
  await switchAccess()
  assert.equal(await toggle.isChecked(),true)
  assert.equal(await admin.locator('#invite').isVisible(),false)
  await admin.screenshot({path:root+'/access-admin.png'})
  await guest.reload()
  await guest.locator('#library .link-library').waitFor()
  await guest.locator('#dock.idle .mini-now').click()
  await guest.locator('#hero.idle').waitFor()
  assert.equal(await guest.locator('.welcome').count(),0)
  await settings(guest).click()
  assert.equal(await guest.locator('#invite,[data-link=out],[data-link=music],#guest-access,[data-speaker]').count(),0)
  await guest.screenshot({path:root+'/access-guest.png'})
  await guest.locator('[data-link=login]').click()
  await guest.locator('input[name=name]').fill('本地测试')
  await guest.locator('input[name=password]').fill('not-a-real-test-account')
  await guest.locator('button[type=submit]').click()
  await guest.locator('#sheet').waitFor({state:'hidden'})
  await settings(guest).click()
  await guest.locator('#guest-access:checked').waitFor()
  await guest.locator('[data-link=out]').click()
  await guest.locator('#sheet').waitFor({state:'hidden'})
  await settings(guest).click()
  await guest.locator('[data-link=login]').waitFor()
  await switchAccess()
  assert.equal(await toggle.isChecked(),false)
  await guest.locator('.welcome form').waitFor({timeout:9000})
  await admin.locator('#sheet .close').click()
  assert.deepEqual(errors,[])
 }finally{await guest.close()}
}
