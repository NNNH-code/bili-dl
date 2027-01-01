(() => {
  'use strict';
  function post(message) {
    try { parent.postMessage(message, '*'); } catch (_) { /* ignore */ }
  }
  window.addEventListener('message', (ev) => {
    if (ev.source !== parent) return;
    const data = ev.data || {};
    if (data.type !== 'bilidl-geetest-start') return;
    const runId = data.runId;
    if (typeof window.initGeetest !== 'function') {
      post({ type: 'bilidl-geetest-error', runId, message: '极验脚本加载失败，请检查网络后重试。' });
      return;
    }
    try {
      window.initGeetest({
        gt: data.gt,
        challenge: data.challenge,
        offline: false,
        new_captcha: true,
        product: 'float',
        lang: 'zh-cn',
        width: '100%',
      }, (captcha) => {
        captcha.appendTo('#gt');
        captcha.onReady(() => post({ type: 'bilidl-geetest-ready', runId }));
        captcha.onError(() => post({ type: 'bilidl-geetest-error', runId, message: '极验组件出错，请点击「取消」后重试。' }));
        captcha.onClose(() => post({ type: 'bilidl-geetest-ready', runId }));
        captcha.onSuccess(() => {
          const result = captcha.getValidate();
          if (!result || !result.geetest_validate || !result.geetest_seccode) {
            post({ type: 'bilidl-geetest-error', runId, message: '验证结果不完整，请重新验证。' });
            return;
          }
          post({ type: 'bilidl-geetest-result', runId, validate: result.geetest_validate, seccode: result.geetest_seccode });
        });
      });
    } catch (e) {
      post({ type: 'bilidl-geetest-error', runId, message: e.message || '极验初始化失败' });
    }
  });
})();
