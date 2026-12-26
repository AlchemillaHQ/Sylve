<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { changeADMembership, getActiveDirectory } from '$lib/api/directory-services';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import type { ActiveDirectory } from '$lib/types/directory-services';
	import { formatDirectoryServiceError } from '$lib/utils/directory-services';
	import { getAPIErrorText } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { typing } from '../../typing.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import Toggle from '../../VMs/Create/Toggle.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import { errorOf, usernameProblem } from './ad';

	let {
		hostname,
		ad,
		leave,
		onClose,
		onDone
	}: {
		hostname: string;
		ad: ActiveDirectory;
		leave: boolean;
		onClose: () => void;
		onDone: () => void;
	} = $props();

	const id = $props.id();
	const host = untrack(() => hostname);
	const current = untrack(() => ad);
	const leaving = untrack(() => leave);
	const cleanup = leaving && current.membershipPending === 'leave-cleanup';
	const finishing = !leaving && current.joined && current.membershipPending === 'join';
	const keytab = !leaving && Boolean(current.keytabId);
	const saved = !leaving && !keytab && current.joinPasswordConfigured;
	const asks = !cleanup && !finishing && (leaving || (!keytab && !saved));
	let closed = false;

	let username = $state(!leaving && !keytab && !saved ? current.joinUsername : '');
	let password = $state('');
	let localOnly = $state(false);
	let revealed = $state(false);
	let attempted = $state(false);
	let working = $state(false);
	let error = $state('');

	let usernameIssue = $derived.by(() => {
		if (!asks || localOnly) return '';
		if (leaving) return username.trim() ? usernameProblem(username) : password ? 'Required' : '';
		return usernameProblem(username);
	});
	let passwordIssue = $derived(
		!asks || localOnly
			? ''
			: leaving
				? username.trim() && !password
					? 'Required'
					: ''
				: password
					? ''
					: 'Required'
	);
	let valid = $derived(!usernameIssue && !passwordIssue);

	onDestroy(() => {
		closed = true;
		password = '';
	});

	function shown(field: 'username' | 'password', issue: string): string {
		if (typing(`${id}-${field}`)) return '';
		return attempted ? issue : issue && issue !== 'Required' ? issue : '';
	}

	async function submit() {
		attempted = true;
		if (working || !valid) return;
		working = true;
		error = '';
		try {
			const plain = asks && !localOnly;
			const result = await changeADMembership(
				leaving,
				plain ? username.trim() : '',
				plain ? password : '',
				localOnly,
				{ hostname: host }
			);
			password = '';
			if (closed) return;
			if (result.status === 'error') {
				error = formatDirectoryServiceError(getAPIErrorText(result));
				onDone();
				return;
			}
			let warning = '';
			if (!leaving) {
				warning = await getActiveDirectory({ hostname: host })
					.then((next) => next.joinWarning)
					.catch(() => '');
				if (closed) return;
			}
			if (warning) toast.warning(warning, { position: 'bottom-center' });
			else {
				toast.success(
					leaving
						? `Left ${current.domain}`
						: finishing
							? `Finished joining ${current.domain}`
							: `Joined ${current.domain}`,
					{ position: 'bottom-center' }
				);
			}
			onDone();
			onClose();
		} catch (cause) {
			if (!closed) error = errorOf(cause);
		} finally {
			if (!closed) working = false;
		}
	}
</script>

<EditDialog
	title={cleanup
		? 'Finish Leaving the Domain'
		: leaving
			? `Leave ${current.domain}`
			: finishing
				? 'Finish Joining the Domain'
				: `Join ${current.domain}`}
	icon={leaving ? 'icon-[lucide--log-out]' : 'icon-[lucide--log-in]'}
	description="{current.computerName} · {current.domain}"
	saving={working}
	changed={!(attempted && !valid)}
	{error}
	destructive={leaving}
	action={cleanup
		? 'Finish Leaving'
		: leaving
			? 'Leave Domain'
			: finishing
				? 'Finish Joining'
				: 'Join Domain'}
	busy={leaving ? 'Leaving…' : 'Joining…'}
	onSubmit={() => void submit()}
	{onClose}
>
	{#if cleanup}
		<p class="text-sm leading-6">
			The domain membership is already off. This finishes removing it from this node without
			contacting the domain.
		</p>
	{:else if finishing}
		<p class="text-sm leading-6">
			The domain already accepted this node. This finishes setting it up here without joining again.
		</p>
	{:else if leaving}
		<div class="space-y-2 rounded-md border border-amber-500/40 px-3 py-2.5 text-sm leading-6">
			<p>
				{current.computerName} stops being a member of {current.domain}. Domain users lose access to
				its shares. Share permissions and file ACLs that name them are kept.
			</p>
			{#if localOnly}
				<p>
					Only remove the membership from this node when the domain can’t be reached. The computer
					account stays in Active Directory; delete it there yourself.
				</p>
			{/if}
		</div>
	{:else}
		<p class="text-sm leading-6">
			{current.computerName} joins {current.domain} and Active Directory turns on for this node. Each
			share’s permissions still decide who gets in.
			{#if keytab}
				It signs in with the keytab principal <span class="font-mono"
					>{current.kerberosPrincipal}</span
				>.
			{:else if saved}
				It signs in as <span class="font-medium">{current.joinUsername}</span> with the saved password.
			{:else}
				Sign in with a domain account that can join computers. It’s used for this join only and
				isn’t saved.
			{/if}
			{#if current.skipDNSRegistration}
				It won’t register itself in the domain’s DNS.
			{/if}
		</p>
	{/if}

	{#if asks && !localOnly}
		<div class="grid gap-4 sm:grid-cols-2">
			<FieldBlock
				id="{id}-username"
				label="Username"
				help={leaving
					? current.keytabId
						? `A domain account that can remove computers. Leave both empty to use the keytab principal ${current.kerberosPrincipal}.`
						: 'A domain account that can remove computers. Leave both empty to use this node’s own account.'
					: 'A domain account that can join computers, like joinuser or joinuser@AD.EXAMPLE.COM.'}
				error={shown('username', usernameIssue)}
			>
				<Input
					id="{id}-username"
					bind:value={username}
					placeholder={leaving ? 'Optional' : 'Username'}
					autocomplete="off"
					spellcheck="false"
					disabled={working}
					aria-invalid={shown('username', usernameIssue) ? true : undefined}
				/>
			</FieldBlock>
			<FieldBlock
				id="{id}-password"
				label="Password"
				help="Used for this request only."
				error={shown('password', passwordIssue)}
			>
				<div class="flex items-center gap-2">
					<Input
						id="{id}-password"
						type={revealed ? 'text' : 'password'}
						bind:value={password}
						placeholder={leaving ? 'Optional' : 'Password'}
						autocomplete="new-password"
						spellcheck="false"
						class="min-w-0 flex-1"
						disabled={working}
						aria-invalid={shown('password', passwordIssue) ? true : undefined}
					/>
					<Button
						type="button"
						variant="outline"
						size="icon"
						class="size-9 shrink-0"
						disabled={working}
						onclick={() => (revealed = !revealed)}
						aria-label={revealed ? 'Hide password' : 'Show password'}
						aria-pressed={revealed}
					>
						<span
							class="{revealed ? 'icon-[lucide--eye-off]' : 'icon-[lucide--eye]'} size-4"
							aria-hidden="true"
						></span>
					</Button>
				</div>
			</FieldBlock>
		</div>
	{/if}

	{#if leaving && !cleanup}
		<Toggle
			id="{id}-local"
			label="Only Remove It from This Node"
			help="For when the domain can’t be reached. Turns off Active Directory here and removes this node’s machine keytab, without contacting the domain."
			checked={localOnly}
			disabled={working}
			onChange={(value) => (localOnly = value)}
		/>
	{/if}
</EditDialog>
