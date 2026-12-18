import {test,expect} from '@playwright/test';

test('approved app updater states display real progress and restart action only when ready',async({page})=>{
 await page.goto('/tests/fixtures/app-update-actions.html');
 await page.getByRole('button',{name:'Обновить',exact:true}).click();
 await expect(page.getByRole('progressbar')).toHaveAttribute('aria-valuenow','0');
 await page.evaluate(()=>{(window as any).updateFixture.downloaded=64});
 await expect(page.getByRole('progressbar')).toHaveAttribute('aria-valuenow','64');
 await expect(page.getByText('64%',{exact:true})).toBeVisible();
 await expect(page.getByRole('button',{name:/Откат/})).toBeDisabled();
 await expect(page.getByRole('button',{name:'Перезапустить приложение',exact:true})).toHaveCount(0);
 await page.evaluate(()=>{(window as any).updateFixture.phase='installing'});
 await expect(page.getByText('Установка обновления',{exact:true})).toBeVisible();
 await expect(page.getByRole('progressbar')).not.toHaveAttribute('aria-valuenow');
 await expect(page.getByRole('button',{name:'Перезапустить приложение',exact:true})).toHaveCount(0);
 await page.evaluate(()=>{(window as any).updateFixture.phase='ready'});
 await expect(page.getByText('Обновление подготовлено',{exact:true})).toBeVisible();
 await page.getByRole('button',{name:'Перезапустить приложение',exact:true}).click();
 await expect(page.getByText('Перезапуск приложения',{exact:true})).toBeVisible();
 expect(await page.evaluate(()=>(window as any).updateFixture.restarts)).toBe(1);
});
