import { h } from '../util.js';
export default { id: 'live', title: 'Live', mount(host) { host.append(h('div', { class: 'empty', text: 'Live' })); return {}; } };
