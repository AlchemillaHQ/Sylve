<script lang="ts">
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import CustomValueInput from '$lib/components/ui/custom-input/value.svelte';
	import CustomCheckbox from '$lib/components/ui/custom-input/checkbox.svelte';
	import type { BackupTarget } from '$lib/types/cluster/backups';
	import { toast } from 'svelte-sonner';
	import {
		createBackupTarget,
		updateBackupTarget,
		type BackupTargetInput
	} from '$lib/api/cluster/backups';
	import { handleAPIError } from '$lib/utils/http';
	import { watch } from 'runed';
	import SpanWithIcon from '$lib/components/custom/SpanWithIcon.svelte';
	import {
		keyIssue,
		nameIssue,
		portIssue,
		requestError,
		rootIssue,
		sshHostIssue
	} from '$lib/components/zen/Datacenter/Backups/Targets/targets';

	interface Props {
		open: boolean;
		edit: boolean;
		name: string;
		sshHost: string;
		sshPort: number;
		sshKey: string;
		backupRoot: string;
		description: string;
		createBackupRoot: boolean;
		enabled: boolean;
		reload: boolean;
		selectedTarget: BackupTarget | null;
		targets: BackupTarget[];
		disabled?: boolean;
	}

	let {
		open = $bindable(),
		edit = $bindable(),
		name = $bindable(),
		sshHost = $bindable(),
		sshPort = $bindable(),
		sshKey = $bindable(),
		backupRoot = $bindable(),
		description = $bindable(),
		createBackupRoot = $bindable(),
		enabled = $bindable(),
		reload = $bindable(),
		selectedTarget,
		targets,
		disabled = false
	}: Props = $props();

	let loading = $state(false);

	function formIssue(): string {
		const checks: [string, string][] = [
			['Name', nameIssue(name, targets, edit ? (selectedTarget?.id ?? 0) : 0)]
		];
		if (!edit) {
			checks.push(
				['SSH Host', sshHostIssue(sshHost)],
				['SSH Port', portIssue(String(sshPort || 22))],
				['Backup Root', rootIssue(backupRoot)],
				['SSH private key', keyIssue(sshKey)]
			);
		} else if (sshKey.trim()) {
			checks.push(['SSH private key', keyIssue(sshKey)]);
		}
		const failed = checks.find(([, issue]) => issue);
		return failed ? `${failed[0]}: ${failed[1]}` : '';
	}

	async function saveTarget() {
		if (disabled) return;

		const issue = formIssue();
		if (issue) {
			toast.error(issue, { position: 'bottom-center' });
			return;
		}
		if (edit && selectedTarget && sshKey.trim()) {
			if (enabled) {
				toast.error('Disable the target before rotating its SSH key', {
					position: 'bottom-center'
				});
				return;
			}
			if (
				name.trim() !== selectedTarget.name.trim() ||
				description.trim() !== (selectedTarget.description || '').trim()
			) {
				toast.error('Rotate the SSH key separately from metadata changes', {
					position: 'bottom-center'
				});
				return;
			}
		}
		if (
			edit &&
			selectedTarget &&
			enabled !== selectedTarget.enabled &&
			(name.trim() !== selectedTarget.name.trim() ||
				description.trim() !== (selectedTarget.description || '').trim())
		) {
			toast.error('Change enabled state separately from metadata', {
				position: 'bottom-center'
			});
			return;
		}

		const payload: BackupTargetInput = {
			name: name.trim(),
			sshHost: sshHost,
			sshPort: Number(sshPort) || 22,
			sshKey: sshKey || undefined,
			backupRoot: backupRoot,
			createBackupRoot: createBackupRoot,
			description: description,
			enabled: enabled
		};

		loading = true;

		const response = edit
			? await updateBackupTarget(selectedTarget?.id || 0, payload)
			: await createBackupTarget(payload);

		loading = false;

		if (response.status === 'success') {
			toast.success(edit ? 'Backup target updated' : 'Backup target created', {
				position: 'bottom-center'
			});

			open = false;
			reload = true;
			return;
		}

		handleAPIError(response);
		toast.error(
			requestError(response, edit ? 'Failed to update target' : 'Failed to create target'),
			{
				position: 'bottom-center'
			}
		);
	}

	function fill() {
		name = edit ? selectedTarget?.name || '' : '';
		sshHost = edit ? selectedTarget?.sshHost || '' : '';
		sshPort = edit ? selectedTarget?.sshPort || 22 : 22;
		sshKey = '';
		backupRoot = edit ? selectedTarget?.backupRoot || '' : '';
		createBackupRoot = edit ? selectedTarget?.createBackupRoot || false : false;
		description = edit ? selectedTarget?.description || '' : '';
		enabled = edit ? (selectedTarget?.enabled ?? true) : true;
	}

	watch(
		() => open,
		(value) => {
			if (value) fill();
		}
	);
</script>

<Dialog.Root bind:open>
	<Dialog.Content
		class="w-[90%] max-w-xl overflow-hidden p-6"
		showCloseButton={true}
		showResetButton={edit}
		onReset={fill}
		onClose={() => (open = false)}
	>
		<Dialog.Header>
			<Dialog.Title>
				<SpanWithIcon
					icon="icon-[carbon--server-proxy]"
					size="h-5 w-5"
					gap="gap-2"
					title={edit ? 'Edit Backup Target' : 'New Backup Target'}
				/>
			</Dialog.Title>
		</Dialog.Header>

		<div class="grid gap-4 py-0">
			<CustomValueInput
				label="Name"
				placeholder="offsite-backup"
				bind:value={name}
				classes="space-y-1"
			/>

			<div class="grid grid-cols-3 gap-3">
				<div class="col-span-2">
					<CustomValueInput
						label="SSH Host"
						placeholder="root@192.168.1.100"
						bind:value={sshHost}
						disabled={edit}
						classes="space-y-1"
					/>
				</div>
				<CustomValueInput
					label="SSH Port"
					placeholder="22"
					bind:value={sshPort}
					type="number"
					disabled={edit}
					classes="space-y-1"
				/>
			</div>

			<div class="space-y-1">
				<CustomValueInput
					label="SSH Private Key {edit ? '(Leave empty to keep existing)' : ''}"
					placeholder="-----BEGIN OPENSSH PRIVATE KEY-----&#10;...&#10;-----END OPENSSH PRIVATE KEY-----"
					bind:value={sshKey}
					type="textarea"
					disabled={edit && (selectedTarget?.enabled !== false || enabled)}
					classes="space-y-1"
					textAreaClasses="min-h-[80px]! max-h-[200px]! h-28 [field-sizing:fixed] overflow-y-auto break-all"
				/>
				<p class="text-muted-foreground text-xs">
					{#if edit && selectedTarget?.enabled !== false}
						Disable and save the target before rotating its key.
					{:else}
						The matching public key must already be authorized on the backup target.
					{/if}
				</p>
			</div>

			<CustomValueInput
				label="Backup Root"
				placeholder="tank/Backups"
				bind:value={backupRoot}
				disabled={edit}
				classes="space-y-1"
			/>

			<CustomValueInput
				label="Description"
				placeholder="Offsite backup server in datacenter"
				bind:value={description}
				classes="space-y-1"
			/>

			<div class="flex items-center gap-4">
				{#if !edit}
					<CustomCheckbox
						label="Create Backup Root"
						bind:checked={createBackupRoot}
						classes="flex items-center gap-2"
					/>
				{/if}

				<CustomCheckbox
					label="Enabled"
					bind:checked={enabled}
					disabled={edit && sshKey.trim() !== ''}
					classes="flex items-center gap-2"
				/>
			</div>
			{#if edit}
				<p class="text-muted-foreground text-xs">
					SSH endpoint and backup root are immutable. Create a new target to change them.
				</p>
			{/if}
		</div>

		<Dialog.Footer>
			<Button onclick={saveTarget} disabled={loading || disabled}>
				{#if loading}
					<div class="flex items-center gap-1">
						<span class="icon-[mdi--loading] h-4 w-4 animate-spin"></span>
						<span>{edit ? 'Updating' : 'Creating'}</span>
					</div>
				{:else}
					{edit ? 'Update' : 'Create'}
				{/if}
			</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
