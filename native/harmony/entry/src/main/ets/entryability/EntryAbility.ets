import { UIAbility } from '@kit.AbilityKit';
import { window } from '@kit.ArkUI';
import { webview } from '@kit.ArkWeb';

export default class EntryAbility extends UIAbility {
  onWindowStageCreate(windowStage: window.WindowStage): void {
    webview.WebviewController.setWebDebuggingAccess(false);
    windowStage.loadContent('pages/Index');
  }

  onBackground(): void {
    webview.WebCookieManager.saveCookieAsync().catch(() => {});
  }
}
