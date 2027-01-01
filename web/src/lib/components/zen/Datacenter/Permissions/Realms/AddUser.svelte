<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { createRealmUser } from '$lib/api/auth/permissions';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import type { AuthRealm, User } from '$lib/types/auth';
	import { isValidEmail } from '$lib/utils/string';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import FieldBlock from '../../../VMs/Create/Field.svelte';
	import EditDialog from '../../../VMs/VM/EditDialog.svelte';
	import { typing } from '../../../typing.svelte';
	import { technicalDetail } from '../../Backups/shared';
	import { userError } from '../access.svelte';

	let {
		realm,
		users,
		onClose,
		onDone
	}: {
		realm: AuthRealm;
		users: User[];
		onClose: () => void;
		onDone: () => void;
	} = $props();

	const id = $props.id();
	const target = untrack(() => realm);
	const USERNAME = /^[a-z0-9_][a-z0-9._@+-]{0,63}$/;

	let username = $state('');
	let fullName = $state('');
	let email = $state('');
	let notes = $state('');
	let touched = $state({ username: false, email: false });
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let saveDetail = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	let name = $derived(username.trim());
	let issues = $derived({
		username: !name
			? 'Required'
			: !USERNAME.test(name)
				? 'Lowercase letters, digits and . _ @ + -'
				: users.some((user) => user.username === `${name}@${target.name}`)
					? 'Already added'
					: '',
		email: email.trim() && !isValidEmail(email.trim()) ? 'Not a valid email address' : ''
	});

	function shown(field: keyof typeof issues): string {
		if (typing(`${id}-${field}`)) return '';
		const issue = issues[field];
		return attempted || (touched[field] && issue !== 'Required') ? issue : '';
	}

	async function submit() {
		attempted = true;
		if (saving || issues.username || issues.email) return;
		const fallback = 'The user couldn’t be added.';
		saving = true;
		saveError = '';
		saveDetail = '';
		try {
			const response = await createRealmUser(target.name, {
				username: name,
				fullName: fullName.trim(),
				email: email.trim(),
				notes: notes.trim()
			});
			if (closed) return;
			if (response.status !== 'success') {
				saveError = userError(response, fallback);
				saveDetail = technicalDetail(response);
				return;
			}
			toast.success(`Added ${name}@${target.name}. Their first sign-in binds the account`, {
				position: 'bottom-center'
			});
			onDone();
			onClose();
		} catch {
			if (!closed) saveError = fallback;
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title="Add User to {target.label || target.name}"
	icon="icon-[lucide--user-plus]"
	description="Add a user before their first sign-in."
	action="Add User"
	busy="Adding…"
	{saving}
	changed
	error={saveError}
	detail={saveDetail}
	onSubmit={() => void submit()}
	{onClose}
>
	<div class="grid gap-4 sm:grid-cols-2">
		<FieldBlock
			id="{id}-username"
			label="Username"
			help="The value of the provider’s {target.usernameClaim} claim for this person. Their first sign-in with it binds the account, so you can give them grants now."
			note="{name || '…'}@{target.name}"
			error={shown('username')}
		>
			<Input
				id="{id}-username"
				value={username}
				placeholder="Username"
				autocomplete="off"
				autocapitalize="none"
				spellcheck={false}
				disabled={saving}
				oninput={(event) => (username = event.currentTarget.value)}
				onblur={() => (touched.username = true)}
				aria-invalid={shown('username') ? true : undefined}
				aria-describedby={shown('username') ? `${id}-username-error` : undefined}
			/>
		</FieldBlock>
		<FieldBlock
			id="{id}-fullName"
			label="Full Name"
			help="Optional. Shown instead of the username. Each sign-in replaces it with the provider’s name, or clears it if the provider sends none."
		>
			<Input
				id="{id}-fullName"
				value={fullName}
				placeholder="Optional"
				autocomplete="off"
				disabled={saving}
				oninput={(event) => (fullName = event.currentTarget.value)}
			/>
		</FieldBlock>
	</div>
	<FieldBlock
		id="{id}-email"
		label="Email"
		help="Optional. Each sign-in replaces it with the provider’s email, or clears it if the provider sends none."
		error={shown('email')}
	>
		<Input
			id="{id}-email"
			type="email"
			value={email}
			placeholder="Optional"
			autocomplete="off"
			spellcheck={false}
			disabled={saving}
			oninput={(event) => (email = event.currentTarget.value)}
			onblur={() => (touched.email = true)}
			aria-invalid={shown('email') ? true : undefined}
			aria-describedby={shown('email') ? `${id}-email-error` : undefined}
		/>
	</FieldBlock>
	<FieldBlock id="{id}-notes" label="Notes" help="Optional notes for other admins.">
		<Textarea
			id="{id}-notes"
			value={notes}
			placeholder="Optional"
			rows={3}
			disabled={saving}
			oninput={(event) => (notes = event.currentTarget.value)}
		/>
	</FieldBlock>
</EditDialog>
