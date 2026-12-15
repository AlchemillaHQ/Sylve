import type { Column, Row } from '$lib/types/components/tree-table';
import type { Download } from '$lib/types/utilities/downloader';
import type { CellComponent } from 'tabulator-tables';
import { formatBytesBinary } from '../bytes';
import { generateNumberFromString } from '../numbers';
import { renderWithIcon } from '../table';
import { escapeHTML } from '../string';

export function generateTableData(data: Download[]): { rows: Row[]; columns: Column[] } {
	const columns: Column[] = [
		{
			field: 'id',
			title: 'ID',
			visible: false
		},
		{
			field: 'uuid',
			title: 'UUID',
			visible: false
		},
		{
			field: 'name',
			title: 'Name',
			formatter: (cell: CellComponent) => {
				const value = cell.getValue();
				const row = cell.getRow();
				const data = row.getData();
				if (data.type !== '-') {
					if (data.type === 'torrent') {
						const placeholder =
							data.status === 'pending' || data.status === 'processing'
								? 'Loading torrent…'
								: 'Unnamed torrent';
						return renderWithIcon('mdi:magnet', value || placeholder);
					} else if (data.type === 'http') {
						return renderWithIcon('mdi:internet', value);
					} else {
						return renderWithIcon('mdi:file', value);
					}
				}

				return renderWithIcon('mdi:file', value);
			}
		},
		{
			field: 'type',
			title: 'dType',
			visible: false
		},
		{
			field: 'utype',
			title: 'Type',
			formatter: (cell: CellComponent) => {
				const value = cell.getValue();
				if (value === 'base-rootfs') {
					return renderWithIcon('mdi:database', 'Base RootFS');
				} else if (value === 'cloud-init') {
					return renderWithIcon('mdi:cloud', 'Cloud-Init');
				} else if (value === 'uncategorized') {
					return renderWithIcon('mdi:folder-question', 'Uncategorized');
				} else {
					return renderWithIcon('mdi:folder-question', 'Uncategorized');
				}
			}
		},
		{
			field: 'extract',
			title: 'Extract / Convert',
			formatter: (cell: CellComponent) => {
				const autoExtract = cell.getRow().getData().automaticExtraction;
				const autoRaw = cell.getRow().getData().automaticRawConversion;
				if (autoExtract && autoRaw) {
					return renderWithIcon('mdi:package-variant-closed', 'Extracted & Raw Converted');
				} else if (autoExtract) {
					return renderWithIcon('mdi:package-variant-closed', 'Extracted');
				} else if (autoRaw) {
					return renderWithIcon('mdi:package-variant-closed', 'Raw Converted');
				}
				return '-';
			}
		},
		{
			field: 'storagePool',
			title: 'Storage',
			formatter: (cell: CellComponent) => escapeHTML(cell.getValue() || 'Default')
		},
		{
			field: 'size',
			title: 'Size',
			formatter: (cell: CellComponent) => {
				const value = cell.getValue();
				const error = cell.getRow().getData().error;

				if (error) {
					return '-';
				}

				if (value === 0 || value === '0') {
					return renderWithIcon('eos-icons:three-dots-loading', '');
				}

				return formatBytesBinary(value);
			}
		},
		{
			field: 'progress',
			title: 'Progress',
			formatter: (cell: CellComponent) => {
				const value = cell.getValue();
				const error = cell.getRow().getData().error;
				const status = cell.getRow().getData().status;

				if (status === 'processing' && (value === 0 || value === '-')) {
					return renderWithIcon('eos-icons:three-dots-loading', 'Processing');
				}

				if (error) {
					if (error.includes('failed to verify certificate')) {
						return renderWithIcon(
							'mdi:alert-circle-outline',
							'Error',
							'',
							'Certificate verification failed'
						);
					} else {
						return renderWithIcon('mdi:alert-circle-outline', 'Error', '', escapeHTML(error));
					}
				}

				if (value === '-') {
					return '-';
				}

				if (value >= 0 && value < 100) {
					return renderWithIcon('line-md:downloading-loop', `${value} %`);
				}

				return renderWithIcon('lets-icons:check-fill', '100 %');
			},
			copyOnClick: true,
			copyValue: (cell: CellComponent) => {
				// const value = cell.getValue();
				// if (typeof value === 'number') {
				//     return `${value} %`;
				// }
				// return value;
				// check if we have error.. if we do then we copy that
				const error = cell.getRow().getData().error;
				if (error) {
					return error;
				}

				const value = cell.getValue();
				if (typeof value === 'number') {
					return `${value} %`;
				}
				return value;
			}
		},
		{
			field: 'parentUUID',
			title: 'Parent UUID',
			visible: false
		}
	];

	const rows: Row[] = [];

	for (const download of data) {
		const row: Row = {
			id: download.id,
			uuid: download.uuid,
			storagePool: download.storagePool,
			name: download.name,
			size: download.size,
			type: download.type,
			utype: download.uType,
			progress: download.progress,
			error: download.error,
			status: download.status,
			automaticExtraction: download.automaticExtraction,
			automaticRawConversion: download.automaticRawConversion,
			children: []
		};

		for (const file of download.files) {
			const childRow: Row = {
				id: generateNumberFromString(file.id + 'file'),
				uuid: '-',
				name: file.name,
				size: file.size,
				type: '-',
				children: [],
				progress: '-',
				parentUUID: download.uuid,
				storagePool: download.storagePool,
				status: '-'
			};

			row.children?.push(childRow);
		}

		rows.push(row);
	}

	return {
		rows: rows,
		columns: columns
	};
}

export interface DownloadImageOption {
	label: string;
	value: string;
	disabled?: boolean;
	description?: string;
	kind: 'iso' | 'disk';
}

const diskImageExtensions = [
	'.img',
	'.raw',
	'.qcow',
	'.qcow2',
	'.qed',
	'.vdi',
	'.vmdk',
	'.vpc',
	'.vhd',
	'.vhdx'
];
const compressedExtensions = ['.gz', '.bz2', '.xz', '.zst', '.zstd', '.z'];

function filename(path: string): string {
	return path.split(/[\\/]/).filter(Boolean).pop() || path;
}

function imageKind(name: string, includeImg: boolean): DownloadImageOption['kind'] | null {
	const normalizedName = name.toLowerCase();
	if (normalizedName.endsWith('.iso')) return 'iso';
	if (includeImg && diskImageExtensions.some((extension) => normalizedName.endsWith(extension))) {
		return 'disk';
	}
	return null;
}

function compressedImageKind(
	name: string,
	includeImg: boolean
): DownloadImageOption['kind'] | null {
	const normalizedName = name.toLowerCase();
	const compressionExtension = compressedExtensions.find((extension) =>
		normalizedName.endsWith(extension)
	);
	if (!compressionExtension) return null;
	return imageKind(name.slice(0, -compressionExtension.length), includeImg);
}

export function getISOs(downloads: Download[], includeImg: boolean = false): DownloadImageOption[] {
	const options: DownloadImageOption[] = [];

	for (const download of downloads || []) {
		if (download.progress !== 100 || download.status !== 'done') continue;

		const candidates: string[] = [];
		const addCandidate = (path: string | undefined) => {
			if (!path) return;
			const name = filename(path.trim());
			if (name && !candidates.includes(name)) candidates.push(name);
		};

		// These paths reflect files on disk. The editable display name does not, so
		// changing it must not make a compressed image appear usable.
		addCandidate(download.extractedPath);
		if (download.type === 'torrent') {
			const files = [...(download.files || [])].sort((a, b) => a.id - b.id);
			for (const file of files) addCandidate(file.name);
		} else {
			addCandidate(download.path);
		}

		let option: DownloadImageOption | null = null;
		for (const name of candidates) {
			const kind = imageKind(name, includeImg);
			if (!kind) continue;
			option = { label: name, value: download.uuid, kind };
			break;
		}

		if (!option) {
			for (const name of candidates) {
				const kind = compressedImageKind(name, includeImg);
				if (!kind) continue;
				option = {
					label: name,
					value: download.uuid,
					disabled: true,
					description:
						download.type === 'torrent'
							? 'Extract externally, then add by path'
							: 'Extract in Downloader first',
					kind
				};
				break;
			}
		}

		if (option) options.push(option);
	}

	return options;
}

export interface InstallMedia {
	value: string;
	name: string;
	file: string;
	cloud: boolean;
	blocked: string;
}

function withoutCompression(name: string): string {
	const normalizedName = name.toLowerCase();
	const extension = compressedExtensions.find((entry) => normalizedName.endsWith(entry));
	return extension ? name.slice(0, -extension.length) : name;
}

export function getInstallMedia(downloads: Download[], cloudInit: boolean): InstallMedia[] {
	const byUUID = new Map((downloads || []).map((download) => [download.uuid, download]));
	const media: InstallMedia[] = [];

	for (const option of getISOs(downloads, true)) {
		const download = byUUID.get(option.value);
		if (!download || download.uType === 'base-rootfs') continue;
		const cloud = download.uType === 'cloud-init';
		if (cloudInit && !cloud) continue;
		if (
			!cloudInit &&
			option.kind === 'disk' &&
			!/\.(img|raw)$/i.test(withoutCompression(option.label))
		) {
			continue;
		}
		media.push({
			value: option.value,
			name: download.name.trim() || option.label,
			file: option.label,
			cloud,
			blocked: option.disabled ? option.description || 'It can’t be used yet' : ''
		});
	}

	return media;
}
