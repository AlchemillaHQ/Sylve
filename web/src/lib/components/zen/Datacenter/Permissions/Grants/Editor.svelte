<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { deleteGrant, setGrant } from '$lib/api/auth/permissions';
	import { getSwitches } from '$lib/api/network/switch';
	import { getPoolsResult } from '$lib/api/zfs/pool';
	import * as Select from '$lib/components/ui/select/index.js';
	import { allowed, isSuperuser, loadPermissions } from '$lib/stores/permissions.svelte';
	import { subjectOf, type ACLGrant } from '$lib/types/auth';
	import { plural } from '$lib/utils';
	import { isAPIResponse } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import FieldBlock from '../../../VMs/Create/Field.svelte';
	import Toggle from '../../../VMs/Create/Toggle.svelte';
	import EditDialog from '../../../VMs/VM/EditDialog.svelte';
	import { technicalDetail } from '../../Backups/shared';
	import Picker from '../Picker.svelte';
	import {
		choosesPropagation,
		displayName,
		grantKey,
		passesDown,
		memberCount,
		place,
		reach,
		roleAreas,
		roleSummary,
		userError,
		type Option
	} from '../access.svelte';
	import type { AccessData } from '../data.svelte';

	let {
		grant,
		data,
		nodes,
		fixed,
		preset,
		onClose,
		onDone
	}: {
		grant?: ACLGrant;
		data: AccessData;
		nodes: Record<string, string>;
		fixed?: string;
		preset?: Pick<ACLGrant, 'subjectType' | 'subject'>;
		onClose: () => void;
		onDone: () => void;
	} = $props();

	type Kind = {
		value: string;
		label: string;
		path?: string;
		prefix?: string;
		pick?: 'node' | 'vm' | 'jail' | 'container' | 'pool' | 'switch';
		texts?: { choose: string; search: string; none: string };
	};

	const KINDS: Kind[] = [
		{ value: 'root', label: 'Everywhere', path: '/' },
		{ value: 'nodes', label: 'All Nodes', path: '/nodes' },
		{
			value: 'node',
			label: 'A Node',
			prefix: '/nodes/',
			pick: 'node',
			texts: { choose: 'Choose a Node', search: 'Search nodes…', none: 'No nodes match.' }
		},
		{ value: 'vms', label: 'All VMs', path: '/vm' },
		{
			value: 'vm',
			label: 'A VM',
			prefix: '/vm/',
			pick: 'vm',
			texts: { choose: 'Choose a VM', search: 'Search VMs…', none: 'No VMs match.' }
		},
		{ value: 'jails', label: 'All Jails', path: '/jail' },
		{
			value: 'jail',
			label: 'A Jail',
			prefix: '/jail/',
			pick: 'jail',
			texts: { choose: 'Choose a Jail', search: 'Search jails…', none: 'No jails match.' }
		},
		{ value: 'containers', label: 'All Containers', path: '/container' },
		{
			value: 'container',
			label: 'A Container',
			prefix: '/container/',
			pick: 'container',
			texts: {
				choose: 'Choose a Container',
				search: 'Search containers…',
				none: 'No containers match.'
			}
		},
		{ value: 'storage', label: 'All Storage', path: '/storage' },
		{ value: 'pool', label: 'A Pool', prefix: '/storage/', pick: 'pool' },
		{ value: 'switches', label: 'All Switches', path: '/switch' },
		{ value: 'switch', label: 'A Switch', prefix: '/switch/', pick: 'switch' },
		{ value: 'access', label: 'Users and Permissions', path: '/access' }
	];

	function parse(path: string): { kind: string; target: string } {
		const fixed = KINDS.find((entry) => entry.path === path);
		if (fixed) return { kind: fixed.value, target: '' };
		const nested = KINDS.find((entry) => entry.prefix && path.startsWith(entry.prefix));
		return nested
			? { kind: nested.value, target: path.slice(nested.prefix!.length) }
			: { kind: 'root', target: '' };
	}

	const id = $props.id();
	const original = untrack(() => grant);
	const given = untrack(() => preset);
	const editing = original !== undefined;
	const start = parse(original?.path ?? untrack(() => fixed) ?? '/');

	let subjectType = $state<'user' | 'group'>(original?.subjectType ?? given?.subjectType ?? 'user');
	let subject = $state(original?.subject ?? given?.subject ?? '');
	let kind = $state(start.kind);
	let target = $state(start.target);
	let role = $state(original?.role ?? '');
	let propagate = $state(original?.propagate ?? true);
	let attempted = $state(false);
	let named = $state<{ pool: Option[]; switch: Option[] } | null>(null);
	let saving = $state(false);
	let saveError = $state('');
	let saveDetail = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	let resources = $derived(data.resources ?? []);
	let current = $derived(KINDS.find((entry) => entry.value === kind) ?? KINDS[0]);
	let path = $derived(current.path ?? `${current.prefix}${target.trim()}`);
	let choosable = $derived(choosesPropagation(path));
	let next = $derived<ACLGrant>({
		path,
		subjectType,
		subject,
		role,
		propagate: choosable ? propagate : true
	});

	$effect(() => {
		if ((current.pick === 'pool' || current.pick === 'switch') && named === null) {
			untrack(() => void loadNamed());
		}
	});

	async function loadNamed() {
		const pools: Record<string, string[]> = {};
		const switches: Record<string, string[]> = {};
		await Promise.all(
			Object.keys(nodes).map(async (hostname) => {
				const [poolList, switchList] = await Promise.all([
					getPoolsResult(false, { hostname }).catch(() => null),
					getSwitches(hostname).catch(() => null)
				]);
				if (Array.isArray(poolList)) {
					for (const pool of poolList) (pools[pool.name] ??= []).push(hostname);
				}
				if (switchList && !isAPIResponse(switchList)) {
					for (const entry of [...switchList.standard, ...switchList.manual]) {
						(switches[entry.name] ??= []).push(hostname);
					}
				}
			})
		);
		if (closed) return;
		const options = (found: Record<string, string[]>, icon: string): Option[] =>
			Object.entries(found)
				.map(([name, hosts]) => ({
					value: name,
					label: name,
					detail: hosts.sort().join(', '),
					icon
				}))
				.sort((a, b) => a.label.localeCompare(b.label));
		named = {
			pool: options(pools, 'icon-[mdi--database]'),
			switch: options(switches, 'icon-[mdi--switch]')
		};
	}
	let roleInfo = $derived(data.roles?.find((entry) => entry.name === role));

	let subjects = $derived.by((): Option[] => {
		if (subjectType === 'group') {
			return (data.groups ?? []).map((group) => ({
				value: group.name,
				label: group.name,
				detail: plural(memberCount(group, data.users ?? []), ['# member', '# members']),
				icon: 'icon-[lucide--users]'
			}));
		}
		return (data.users ?? [])
			.map((user) => ({
				value: subjectOf(user),
				label: displayName(user),
				detail: subjectOf(user),
				icon: 'icon-[lucide--user]'
			}))
			.sort((a, b) => a.label.localeCompare(b.label));
	});

	let targets = $derived.by((): Option[] => {
		switch (current.pick) {
			case 'node':
				return Object.entries(nodes)
					.map(([hostname, nodeId]) => ({
						value: nodeId,
						label: hostname,
						detail: nodeId.slice(0, 8),
						icon: 'icon-[mdi--server]'
					}))
					.sort((a, b) => a.label.localeCompare(b.label));
			case 'vm':
				return resources
					.flatMap((node) =>
						(node.vms ?? []).map((vm) => ({
							value: String(vm.rid),
							label: vm.name,
							detail: `${vm.rid} · ${node.hostname}`,
							icon: 'icon-[material-symbols--monitor-outline]'
						}))
					)
					.sort((a, b) => Number(a.value) - Number(b.value));
			case 'jail':
				return resources
					.flatMap((node) =>
						(node.jails ?? []).map((jail) => ({
							value: String(jail.ctId),
							label: jail.name,
							detail: `${jail.ctId} · ${node.hostname}`,
							icon: 'icon-[hugeicons--prison]'
						}))
					)
					.sort((a, b) => Number(a.value) - Number(b.value));
			case 'container':
				return resources
					.flatMap((node) =>
						(node.containers ?? []).map((container) => ({
							value: String(container.ocId),
							label: container.title || container.name,
							detail: `${container.ocId} · ${node.hostname}`,
							icon: 'icon-[lucide--container]'
						}))
					)
					.sort((a, b) => Number(a.value) - Number(b.value));
			case 'pool':
			case 'switch':
				return named?.[current.pick] ?? [];
			default:
				return [];
		}
	});

	let roles = $derived(
		[...(data.roles ?? [])]
			.sort((a, b) => Number(b.builtin) - Number(a.builtin) || a.name.localeCompare(b.name))
			.map((entry) => ({
				value: entry.name,
				label: entry.name,
				detail: roleSummary(entry.privileges)
			}))
	);

	let issues = $derived({
		subject: subject ? '' : 'Required',
		target: targetIssue(),
		role: roleIssue()
	});
	let invalid = $derived(Object.values(issues).some(Boolean));
	let changed = $derived(
		!editing ||
			grantKey(next) !== grantKey(original) ||
			(passesDown(path) && next.propagate !== original.propagate)
	);

	function targetIssue(): string {
		if (current.pick && !target.trim()) return 'Required';
		return allowed('Permissions.Modify', path) ? '' : 'You can’t manage permissions here';
	}

	function customPlace(typed: string): string {
		return typed && !/[\s/]/.test(typed) ? typed : '';
	}

	function roleIssue(): string {
		if (!role) return 'Required';
		const duplicate = (data.grants ?? []).some(
			(entry) =>
				grantKey(entry) === grantKey(next) && (!original || grantKey(entry) !== grantKey(original))
		);
		if (duplicate) return 'Already granted';
		if (!isSuperuser() && roleInfo?.privileges.some((privilege) => !allowed(privilege, path))) {
			return 'You don’t hold all of its privileges here';
		}
		return '';
	}

	function shown(field: keyof typeof issues): string {
		const issue = issues[field];
		return attempted || issue !== 'Required' ? issue : '';
	}

	function customUser(typed: string): string {
		if (subjectType !== 'user' || !typed || /\s/.test(typed)) return '';
		const at = typed.lastIndexOf('@');
		if (at < 0) return typed.length <= 128 ? `${typed}@pam` : '';
		const name = typed.slice(0, at);
		const realm = typed.slice(at + 1);
		const known =
			realm === 'pam' ||
			realm === 'sylve' ||
			(data.realms ?? []).some((entry) => entry.name === realm);
		return name && name.length <= 128 && known ? typed : '';
	}

	async function submit() {
		attempted = true;
		if (saving || invalid || !changed) return;
		const fallback = editing ? 'The grant couldn’t be saved.' : 'The grant couldn’t be added.';
		const grantToSet = { ...next, subject: subject.trim() };
		saving = true;
		saveError = '';
		saveDetail = '';
		try {
			const response = await setGrant(grantToSet);
			if (closed) return;
			if (response.status !== 'success') {
				saveError = userError(response, fallback);
				saveDetail = technicalDetail(response);
				return;
			}
			if (original && grantKey(original) !== grantKey(grantToSet)) {
				const removed = await deleteGrant(original).catch(() => null);
				if (removed?.status !== 'success') {
					toast.warning('The new grant was added, but the old one couldn’t be removed', {
						position: 'bottom-center'
					});
				}
			}
			toast.success(editing ? 'Grant saved' : 'Grant added', { position: 'bottom-center' });
			void loadPermissions(true);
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
	title={editing ? 'Edit Grant' : 'New Grant'}
	icon="icon-[mdi--account-key]"
	description={fixed
		? editing
			? `Change the role on ${place(fixed, nodes, resources)}.`
			: `Give a user or group a role on ${place(fixed, nodes, resources)}.`
		: editing
			? 'Change who gets which role where.'
			: 'Give a user or group a role.'}
	size="sm:max-w-xl"
	action={editing ? 'Save Changes' : 'Add Grant'}
	busy={editing ? 'Saving…' : 'Adding…'}
	{saving}
	{changed}
	error={saveError}
	detail={saveDetail}
	onSubmit={() => void submit()}
	{onClose}
>
	<FieldBlock
		id="{id}-subject"
		label="Who"
		help="A user, or a group whose members all get the role. Users not on this node can be typed as name@pam."
		error={shown('subject')}
	>
		<div class="flex items-center gap-2">
			<div
				class="bg-muted inline-flex h-9 shrink-0 items-center rounded-md p-0.5"
				role="radiogroup"
				aria-label="User or group"
			>
				{#each [{ value: 'user', label: 'User' }, { value: 'group', label: 'Group' }] as option (option.value)}
					<button
						type="button"
						role="radio"
						aria-checked={subjectType === option.value}
						class="h-8 rounded px-3 text-sm transition-colors {subjectType === option.value
							? 'bg-background font-medium shadow-sm'
							: 'text-muted-foreground hover:text-foreground'}"
						disabled={saving}
						onclick={() => {
							if (subjectType === option.value) return;
							subjectType = option.value as 'user' | 'group';
							subject = '';
						}}
					>
						{option.label}
					</button>
				{/each}
			</div>
			<div class="min-w-0 flex-1">
				<Picker
					id="{id}-subject"
					value={subject}
					options={subjects}
					placeholder={subjectType === 'user' ? 'Choose a User' : 'Choose a Group'}
					search={subjectType === 'user' ? 'Search or type name@pam…' : 'Search groups…'}
					empty={subjectType === 'user'
						? 'No users match. Type name@pam for a PAM user on another node.'
						: 'No groups match. Create one on the Groups page.'}
					custom={customUser}
					exact
					disabled={saving}
					invalid={Boolean(shown('subject'))}
					describedBy={shown('subject') ? `${id}-subject-error` : undefined}
					onChange={(value) => (subject = value)}
				/>
			</div>
		</div>
	</FieldBlock>

	{#if !fixed}
		<FieldBlock
			id="{id}-kind"
			label="Where"
			help="The place the role applies to. Pools and switches are listed from every node by name; you can also type the name of one that doesn’t exist yet."
			note={current.pick && !target.trim() ? `${current.prefix}…` : path}
			error={shown('target')}
		>
			<div class="grid gap-2 {current.pick ? 'sm:grid-cols-2' : ''}">
				<Select.Root
					type="single"
					value={kind}
					onValueChange={(value) => {
						kind = value;
						target = '';
					}}
					disabled={saving}
				>
					<Select.Trigger id="{id}-kind" class="bg-background h-9 w-full dark:hover:bg-input/30">
						<span class="truncate">{current.label}</span>
					</Select.Trigger>
					<Select.Content class="z-60">
						{#each KINDS as entry (entry.value)}
							<Select.Item value={entry.value} label={entry.label} />
						{/each}
					</Select.Content>
				</Select.Root>
				{#if current.pick === 'pool' || current.pick === 'switch'}
					<Picker
						id="{id}-target"
						value={target}
						options={targets}
						placeholder={current.pick === 'pool'
							? 'Choose or Type a Pool'
							: 'Choose or Type a Switch'}
						search={current.pick === 'pool'
							? 'Search or type a pool name…'
							: 'Search or type a switch name…'}
						empty={named === null
							? 'Loading…'
							: current.pick === 'pool'
								? 'No pools match. Type a name to use it.'
								: 'No switches match. Type a name to use it.'}
						custom={customPlace}
						exact
						disabled={saving}
						invalid={Boolean(shown('target'))}
						describedBy={shown('target') ? `${id}-kind-error` : undefined}
						onChange={(value) => (target = value)}
					/>
				{:else if current.pick}
					<Picker
						id="{id}-target"
						value={target}
						options={targets}
						placeholder={current.texts?.choose ?? ''}
						search={current.texts?.search ?? ''}
						empty={data.resources === null ? 'Loading…' : (current.texts?.none ?? '')}
						disabled={saving}
						invalid={Boolean(shown('target'))}
						describedBy={shown('target') ? `${id}-kind-error` : undefined}
						onChange={(value) => (target = value)}
					/>
				{/if}
			</div>
		</FieldBlock>
	{/if}

	<FieldBlock
		id="{id}-role"
		label="Role"
		help={fixed
			? 'What the role allows here. It replaces any broader grant this user or group gets from above. Roles are set up on the Roles page.'
			: 'What the role allows. Roles are set up on the Roles page.'}
		error={shown('role')}
	>
		<Picker
			id="{id}-role"
			value={role}
			options={roles}
			placeholder="Choose a Role"
			search="Search roles…"
			empty={data.roles === null ? 'Loading…' : 'No roles match.'}
			disabled={saving}
			invalid={Boolean(shown('role'))}
			describedBy={shown('role') ? `${id}-role-error` : undefined}
			onChange={(value) => (role = value)}
		/>
		{#if roleInfo}
			<div class="rounded-md border px-3 py-2.5 text-sm">
				{#if roleInfo.privileges.length === 0}
					<p>
						Removes access to {place(path, nodes, resources)}, even when a grant above gives it.
					</p>
				{:else}
					<dl class="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1">
						{#each roleAreas(roleInfo.privileges) as entry (entry.area)}
							<dt class="text-muted-foreground">{entry.name}</dt>
							<dd>{entry.all ? 'Everything' : entry.labels.join(', ')}</dd>
						{/each}
					</dl>
				{/if}
				{#if reach(path, next.propagate)}
					<p class="text-muted-foreground mt-2 border-t pt-2 text-xs">
						{reach(path, next.propagate)}
					</p>
				{/if}
			</div>
		{/if}
	</FieldBlock>

	{#if choosable}
		<Toggle
			id="{id}-propagate"
			label="Applies Below"
			help="On: the role also applies to everything under this place. Off: only to the place itself."
			checked={propagate}
			disabled={saving}
			onChange={(value) => (propagate = value)}
		/>
	{/if}
</EditDialog>
