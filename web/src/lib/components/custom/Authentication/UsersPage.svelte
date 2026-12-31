<script lang="ts">
	import { page } from '$app/state';
	import { getJWTClaims } from '$lib/api/auth';
	import { listGroups } from '$lib/api/auth/groups';
	import { deleteUser, listUsers } from '$lib/api/auth/local';
	import PamUserForm from '$lib/components/custom/Authentication/PamUserForm.svelte';
	import ImportUser from '$lib/components/custom/Authentication/ImportUser.svelte';
	import Passkeys from '$lib/components/custom/Authentication/Passkeys.svelte';
	import TwoFactor from '$lib/components/custom/Authentication/TwoFactor.svelte';
	import { storage } from '$lib';
	import { isDemoMode } from '$lib/demo/runtime';
	import AlertDialog from '$lib/components/custom/Dialog/Alert.svelte';
	import SpanWithIcon from '$lib/components/custom/SpanWithIcon.svelte';
	import TreeTable from '$lib/components/custom/TreeTable.svelte';
	import Search from '$lib/components/custom/TreeTable/Search.svelte';
	import Button from '$lib/components/ui/button/button.svelte';
	import CustomCheckbox from '$lib/components/ui/custom-input/checkbox.svelte';
	import type { APIResponse } from '$lib/types/common';
	import type { Group, User } from '$lib/types/auth';
	import type { Column, Row } from '$lib/types/components/tree-table';
	import {
		handleAPIError,
		isAPIResponse,
		isRequestCancellation,
		updateCache
	} from '$lib/utils/http';
	import { escapeHTML } from '$lib/utils/string';
	import { convertDbTime, getLastUsage } from '$lib/utils/time';
	import { resource, watch } from 'runed';
	import { onDestroy, onMount, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import type { CellComponent } from 'tabulator-tables';

	interface Data {
		node: string;
		users: User[];
		groups: Group[];
		loadErrors: APIResponse[];
	}

	let { data }: { data: Data } = $props();
	const initialData = untrack(() => data);
	let pageActive = true;
	onDestroy(() => {
		pageActive = false;
	});

	function generateTableData(users: User[]): { rows: Row[]; columns: Column[] } {
		const columns: Column[] = [
			{ field: 'id', title: 'ID', visible: false },
			{ field: 'name', title: 'Name' },
			{
				field: 'email',
				title: 'E-Mail',
				formatter: (cell: CellComponent) => {
					const value = cell.getValue();
					return value ? value : '-';
				}
			},
			{
				field: 'uid',
				title: 'UID',
				formatter: (cell: CellComponent) => {
					const value = cell.getValue();
					return value ? String(value) : '-';
				}
			},
			{
				field: 'management',
				title: 'Management'
			},
			{
				field: 'twoFactor',
				title: '2FA'
			},
			{
				field: 'lastUsage',
				title: 'Last Usage',
				formatter: (cell: CellComponent) => {
					const value = cell.getValue();
					return getLastUsage(value);
				}
			},
			{
				field: 'createdAt',
				title: 'Created At',
				formatter: (cell: CellComponent) => {
					const value = cell.getValue();
					return convertDbTime(value);
				}
			}
		];

		const rows: Row[] = users.map((user) => ({
			id: user.id,
			name: user.username,
			email: user.email,
			uid: user.uid,
			management: user.externallyManaged ? 'External' : 'Managed',
			twoFactor: user.twoFactorEnabled ? 'On' : 'Off',
			lastUsage: user.lastLoginTime ? convertDbTime(user.lastLoginTime) : 'Never',
			createdAt: user.createdAt ? convertDbTime(user.createdAt) : 'Never'
		}));

		return { rows, columns };
	}

	const lastUsersByNode: Record<string, User[]> = Object.create(null);
	lastUsersByNode[initialData.node] = initialData.users;
	const users = resource(
		() => data.node,
		async (node, _previousNode, { signal }) => {
			try {
				const result = await listUsers('pam', { hostname: node, signal });
				if (isAPIResponse(result)) {
					handleAPIError(result);
					return lastUsersByNode[node] ?? [];
				}
				lastUsersByNode[node] = result;
				await updateCache('users_pam', result, node);
				return result;
			} catch (error) {
				if (isRequestCancellation(error)) return lastUsersByNode[node] ?? [];
				throw error;
			}
		},
		{
			initialValue: initialData.users
		}
	);

	const lastGroupsByNode: Record<string, Group[]> = Object.create(null);
	lastGroupsByNode[initialData.node] = initialData.groups;
	const groups = resource(
		() => data.node,
		async (node, _previousNode, { signal }) => {
			try {
				const result = await listGroups({ hostname: node, signal });
				if (isAPIResponse(result)) {
					handleAPIError(result);
					return lastGroupsByNode[node] ?? [];
				}
				lastGroupsByNode[node] = result;
				await updateCache('groups', result, node);
				return result;
			} catch (error) {
				if (isRequestCancellation(error)) return lastGroupsByNode[node] ?? [];
				throw error;
			}
		},
		{
			initialValue: initialData.groups
		}
	);

	onMount(() => {
		for (const loadError of initialData.loadErrors) handleAPIError(loadError);
	});

	let reload = $state(false);
	let deleting = $state(false);
	const claims = getJWTClaims();

	function isSelf(user: User): boolean {
		const authType = claims?.custom_claims.authType;
		return (
			user.username === claims?.custom_claims.username &&
			user.source === (authType === 'sylve' ? 'local' : authType)
		);
	}

	function ownTwoFactor(user: User): boolean {
		return !isDemoMode && isSelf(user) && data.node === storage.localHostname;
	}

	watch(
		() => reload,
		(value) => {
			if (value) {
				users.refetch();
				groups.refetch();
				reload = false;
			}
		}
	);

	let tableData = $derived(generateTableData(users.current));
	let query: string = $state('');
	let activeRows: Row[] | null = $state(null);
	let activeRow: Row | null = $derived(activeRows ? (activeRows[0] as Row) : ({} as Row));
	let activeUser: User | undefined = $derived(
		activeRow ? users.current.find((user) => user.id === activeRow.id) : undefined
	);

	let modals = $state({
		create: { open: false },
		delete: { open: false, removeHome: false },
		edit: { open: false },
		passkeys: { open: false },
		twoFactor: { open: false },
		ownTwoFactor: { open: false },
		import: { open: false }
	});

	watch(
		() => data.node,
		() => {
			activeRows = null;
			modals.create.open = false;
			modals.delete.open = false;
			modals.edit.open = false;
			modals.passkeys.open = false;
			modals.twoFactor.open = false;
			modals.ownTwoFactor.open = false;
			modals.import.open = false;
		}
	);
</script>

<svelte:head><title>Users · {page.params.node}</title></svelte:head>

{#snippet button(type: string)}
	{#if activeRows && activeRows.length === 1}
		{#if type === 'delete'}
			<Button
				onclick={() => {
					modals.delete.removeHome = false;
					modals.delete.open = true;
				}}
				size="sm"
				variant="outline"
				class="h-6.5 pointer-events-auto!"
				disabled={deleting || !activeRow || activeRow.name === 'root'}
				title={activeRow && activeRow.name === 'root' ? 'Cannot delete this user' : ''}
			>
				<SpanWithIcon
					icon="icon-[mdi--delete]"
					size="h-4 w-4"
					gap="gap-2"
					title={activeUser?.externallyManaged ? 'Unregister' : 'Delete'}
				/>
			</Button>
		{/if}

		{#if type === 'edit'}
			<Button
				onclick={() => {
					modals.edit.open = !modals.edit.open;
				}}
				size="sm"
				variant="outline"
				class="h-6.5 pointer-events-auto!"
			>
				<SpanWithIcon icon="icon-[mdi--pencil]" size="h-4 w-4" gap="gap-2" title="Edit" />
			</Button>
		{/if}

		{#if type === 'passkeys'}
			<Button
				onclick={() => {
					modals.passkeys.open = !modals.passkeys.open;
				}}
				size="sm"
				variant="outline"
				class="h-6.5 pointer-events-auto!"
				title={activeUser?.passkeyEligible
					? 'Passkeys'
					: 'View existing passkeys; registration is unavailable for this user'}
			>
				<SpanWithIcon icon="icon-[mdi--fingerprint]" size="h-4 w-4" gap="gap-2" title="Passkeys" />
			</Button>
		{/if}

		{#if type === 'twoFactor' && activeUser && ownTwoFactor(activeUser)}
			<Button
				onclick={() => (modals.ownTwoFactor.open = true)}
				size="sm"
				variant="outline"
				class="h-6.5 pointer-events-auto!"
			>
				<SpanWithIcon icon="icon-[mdi--shield-key]" size="h-4 w-4" gap="gap-2" title="2FA" />
			</Button>
		{:else if type === 'twoFactor' && activeUser && !isSelf(activeUser)}
			<Button
				onclick={() => (modals.twoFactor.open = true)}
				size="sm"
				variant="outline"
				class="h-6.5 pointer-events-auto!"
			>
				<SpanWithIcon icon="icon-[mdi--shield-key]" size="h-4 w-4" gap="gap-2" title="2FA" />
			</Button>
		{/if}
	{/if}
{/snippet}

<div class="flex h-full flex-col overflow-hidden">
	<div class="flex h-10 w-full items-center gap-2 border-b p-2">
		<Search bind:query />

		<Button onclick={() => (modals.create.open = !modals.create.open)} size="sm" class="h-6">
			<SpanWithIcon icon="icon-[gg--add]" size="h-4 w-4" gap="gap-2" title="New" />
		</Button>

		{@render button('delete')}
		{@render button('edit')}
		{@render button('passkeys')}
		{@render button('twoFactor')}

		<Button
			onclick={() => (modals.import.open = !modals.import.open)}
			size="sm"
			class="h-6 ml-auto"
		>
			<SpanWithIcon icon="icon-[mdi--import]" size="h-4 w-4" gap="gap-2" title="Import" />
		</Button>
	</div>

	<TreeTable
		data={tableData}
		name="tt-users-pam"
		bind:parentActiveRow={activeRows}
		multipleSelect={false}
		bind:query
		dataTree={false}
	/>
</div>

{#if modals.create.open}
	<PamUserForm
		bind:open={modals.create.open}
		users={users.current}
		groups={groups.current}
		edit={false}
		hostname={data.node}
		bind:reload
	/>
{/if}

{#if modals.edit.open}
	<PamUserForm
		bind:open={modals.edit.open}
		users={users.current}
		groups={groups.current}
		user={activeUser}
		hostname={data.node}
		bind:reload
	/>
{/if}

{#if modals.passkeys.open && activeRow}
	<Passkeys
		bind:open={modals.passkeys.open}
		userId={activeRow.id as number}
		username={String(activeRow.name || '')}
		hostname={data.node}
		registrationEligible={activeUser?.passkeyEligible ?? false}
		bind:reload
	/>
{/if}

{#if modals.import.open}
	<ImportUser bind:open={modals.import.open} hostname={data.node} bind:reload />
{/if}

{#if modals.ownTwoFactor.open}
	<TwoFactor
		onClose={() => {
			modals.ownTwoFactor.open = false;
			reload = true;
		}}
	/>
{/if}

{#if modals.twoFactor.open && activeUser}
	<TwoFactor
		target={{ id: activeUser.id, name: activeUser.username, node: data.node }}
		onClose={() => {
			modals.twoFactor.open = false;
			reload = true;
		}}
	/>
{/if}

<AlertDialog
	bind:open={modals.delete.open}
	loading={deleting}
	loadingLabel="Deleting..."
	keepOpenOnConfirm={true}
	customTitle={activeUser?.externallyManaged
		? 'This removes the Sylve registration and revokes its sessions. The externally managed account, groups, and home directory are left untouched.'
		: `This action cannot be undone. It permanently removes the managed Unix account and associated integrations, along with the Sylve user record.${
				activeUser && activeUser.homeDirectory !== '/nonexistent'
					? ` Home directory: <b class="break-all">${escapeHTML(activeUser.homeDirectory)}</b>`
					: ''
			}`}
	actions={{
		onConfirm: async () => {
			if (deleting || !activeRow) return;
			const hostname = data.node;
			const userID = Number(activeRow.id);
			deleting = true;
			try {
				const response = await deleteUser(userID, modals.delete.removeHome, { hostname });
				if (!pageActive || data.node !== hostname || Number(activeRow?.id) !== userID) return;
				if (isAPIResponse(response)) {
					handleAPIError(response);
					toast.error('Failed to delete user', { position: 'bottom-center' });
					return;
				}

				reload = true;
				activeRows = null;
				modals.delete.open = false;
				toast.success('User deleted', { position: 'bottom-center' });
			} finally {
				deleting = false;
			}
		},
		onCancel: () => {
			modals.delete.open = false;
		}
	}}
>
	{#if activeUser && !activeUser.externallyManaged && activeUser.homeDirectory !== '/nonexistent'}
		<div class="text-sm">
			<CustomCheckbox
				label="Delete Home Directory"
				bind:checked={modals.delete.removeHome}
				disabled={deleting}
			/>
			{#if !modals.delete.removeHome}
				<div
					class="mt-3 flex items-start gap-2 rounded-md border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-sm"
				>
					<span
						class="icon-[mdi--alert-circle-outline] mt-0.5 h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400"
						aria-hidden="true"
					></span>
					<div>
						<p class="font-medium text-amber-600 dark:text-amber-400">Home directory retained</p>
						<p class="mt-0.5 text-muted-foreground">
							The home directory and its contents will remain on disk.
						</p>
					</div>
				</div>
			{/if}
		</div>
	{/if}
</AlertDialog>
