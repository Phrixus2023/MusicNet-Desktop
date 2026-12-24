/* MusicNet Desktop 多语言核心：语言列表与翻译函数（原文为简体中文，字典按语言拆分加载） */
(() => {
  'use strict';
  window.I18N_LANGS = [
    { id: 'system', native: '跟随系统' },
    { id: 'zh-CN', native: '简体中文' },
    { id: 'en', native: 'English' },
    { id: 'ja', native: '日本語' },
    { id: 'ko', native: '한국어' },
    { id: 'ru', native: 'Русский' },
    { id: 'es', native: 'Español' },
  ];
  window.I18N_DICTS = window.I18N_DICTS || {};
  window.mnT = function (lang, text, vars) {
    let out = String(text ?? '');
    if (!lang || lang !== 'zh-CN') {
      const dict = (window.I18N_DICTS && window.I18N_DICTS[lang]) || null;
      if (dict && Object.prototype.hasOwnProperty.call(dict, out)) out = dict[out];
    }
    if (vars) {
      for (const k of Object.keys(vars)) {
        out = out.split('{' + k + '}').join(String(vars[k] ?? ''));
      }
    }
    return out;
  };
})();