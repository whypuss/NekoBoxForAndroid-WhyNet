'use strict';
'require view';

return view.extend({
	render: function() {
		var host = window.location.hostname;
		var uiUrl = 'http://' + host + ':19850/';
		return E('div', { 'class': 'cbi-map' }, [
			E('h2', {}, 'NekoBox (WhyNet / MASQUE / Snell / Naive)'),
			E('p', {}, [
				E('a', {
					'class': 'btn cbi-button cbi-button-action',
					'href': uiUrl,
					'target': '_blank',
					'rel': 'noopener'
				}, '在新分頁開啟 NekoBox 完整介面 (' + uiUrl + ')')
			]),
			E('iframe', {
				'src': uiUrl,
				'style': 'width:100%;height:78vh;border:1px solid rgba(128,128,128,0.25);border-radius:12px;background:#111;'
			})
		]);
	},
	handleSaveApply: null,
	handleSave: null,
	handleReset: null
});
