<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { logOut } from '$lib/api/auth';
	import { changePassword } from '$lib/api/auth/local';
	import SpanWithIcon from '$lib/components/custom/SpanWithIcon.svelte';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import { ui } from '$lib/stores/interface.svelte';
	import type { APIResponse } from '$lib/types/common';
	import { toast } from 'svelte-sonner';

	let { onClose }: { onClose: () => void } = $props();

	const id = $props.id();
	const FALLBACK = 'Your password couldn’t be changed.';
	const MESSAGES: Record<string, string> = {
		password_incorrect: 'Your current password isn’t right.',
		too_many_attempts: 'Too many attempts. Try again later.',
		invalid_password_length: 'The new password has to be 8 to 72 characters.',
		password_managed_externally: 'This account’s password is managed outside Sylve.',
		password_auth_disabled: 'Password sign-in is turned off for this account.'
	};

	let current = $state('');
	let next = $state('');
	let confirm = $state('');
	let busy = $state(false);
	let content = $state<HTMLElement | null>(null);

	const bytes = (value: string) => new TextEncoder().encode(value).length;
	let left = $state({ next: false, confirm: false });
	let badLength = $derived(next !== '' && (bytes(next) < 8 || bytes(next) > 72));
	let incomplete = $derived(!current || !next || badLength || confirm !== next);
	let showBadLength = $derived(badLength && left.next);
	let showMismatch = $derived(
		confirm !== '' && confirm !== next && (left.confirm || confirm.length >= next.length)
	);

	function errorMessage(response: APIResponse): string {
		const text = [response.message, response.error].flat().join(' ');
		const code = Object.keys(MESSAGES).find((key) => text.includes(key));
		return code ? MESSAGES[code] : FALLBACK;
	}

	async function save(event: SubmitEvent) {
		event.preventDefault();
		if (busy || incomplete) return;
		busy = true;
		try {
			const result = await changePassword(current, next);
			if (result.status !== 'success') {
				toast.error(errorMessage(result), { position: 'bottom-center' });
				current = '';
				return;
			}
			await logOut('Password changed. Sign in with your new password.');
		} catch {
			toast.error(FALLBACK, { position: 'bottom-center' });
		} finally {
			busy = false;
		}
	}
</script>

<Dialog.Root open onOpenChange={(open) => !open && onClose()}>
	<Dialog.Content
		bind:ref={content}
		onOpenAutoFocus={(event) => {
			// Focusing a password field straight away opens the browser's password manager over it.
			event.preventDefault();
			content?.focus();
		}}
		class={ui.zen
			? 'flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 sm:max-w-md'
			: 'sm:max-w-md'}
		showCloseButton={!ui.zen}
	>
		{#if ui.zen}
			<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
				<Dialog.Header class="min-w-0 text-left">
					<Dialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
						<span class="icon-[lucide--key-round] size-5 shrink-0" aria-hidden="true"></span>
						Change Password
					</Dialog.Title>
				</Dialog.Header>
				<Button variant="ghost" size="icon" class="size-9 shrink-0" onclick={onClose}>
					<span class="icon-[lucide--x] size-5" aria-hidden="true"></span>
					<span class="sr-only">Close</span>
				</Button>
			</div>
		{:else}
			<Dialog.Header>
				<Dialog.Title>
					<SpanWithIcon icon="icon-[mdi--key]" size="h-5 w-5" gap="gap-2" title="Change Password" />
				</Dialog.Title>
			</Dialog.Header>
		{/if}
		<Dialog.Description class="sr-only">
			Enter your current password, then your new one twice.
		</Dialog.Description>

		<form novalidate class="space-y-4 {ui.zen ? 'overflow-y-auto p-4' : ''}" onsubmit={save}>
			<div class="space-y-2">
				<Label for="{id}-current">Current Password</Label>
				<Input
					id="{id}-current"
					type="password"
					autocomplete="off"
					placeholder="Your current password"
					bind:value={current}
					readonly={busy}
				/>
			</div>
			<div class="space-y-2">
				<Label for="{id}-new">New Password</Label>
				<Input
					id="{id}-new"
					type="password"
					autocomplete="off"
					placeholder="8 to 72 characters"
					aria-invalid={showBadLength}
					onblur={() => (left.next = next !== '')}
					bind:value={next}
					readonly={busy}
				/>
			</div>
			<div class="space-y-2">
				<div class="flex items-center gap-1.5">
					<Label for="{id}-confirm">Confirm New Password</Label>
					{#if showMismatch}
						<span id="{id}-confirm-hint" class="text-destructive text-sm leading-none">
							(Doesn’t Match)
						</span>
					{/if}
				</div>
				<Input
					id="{id}-confirm"
					type="password"
					autocomplete="off"
					placeholder="Repeat the new password"
					aria-invalid={showMismatch}
					aria-describedby={showMismatch ? `${id}-confirm-hint` : undefined}
					onblur={() => (left.confirm = confirm !== '')}
					bind:value={confirm}
					readonly={busy}
				/>
			</div>
			<div class="flex justify-end">
				<Button type="submit" disabled={busy || incomplete}>
					{#if busy}
						<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
						></span>
					{/if}
					Change Password
				</Button>
			</div>
		</form>
	</Dialog.Content>
</Dialog.Root>
