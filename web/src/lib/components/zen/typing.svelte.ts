import { browser } from '$app/environment';

let active = $state('');

function textField(target: EventTarget | null): target is HTMLInputElement | HTMLTextAreaElement {
	if (target instanceof HTMLTextAreaElement) return true;
	return (
		target instanceof HTMLInputElement &&
		!['checkbox', 'radio', 'range', 'file', 'color'].includes(target.type)
	);
}

if (browser) {
	document.addEventListener(
		'input',
		(event) => {
			if (textField(event.target)) active = event.target.id;
		},
		true
	);
	document.addEventListener(
		'focusout',
		(event) => {
			if (textField(event.target)) queueMicrotask(() => (active = ''));
		},
		true
	);
	document.addEventListener(
		'keydown',
		(event) => {
			if (event.key === 'Enter' && !event.isComposing && event.target instanceof HTMLInputElement) {
				active = '';
			}
		},
		true
	);
	document.addEventListener('submit', () => (active = ''), true);
}

export function typing(id: string): boolean {
	return active !== '' && (active === id || active.startsWith(`${id}-`));
}
