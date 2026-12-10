#!/usr/bin/env python3
"""Package the six ImageGen RGBA cuts without adding background or effects."""
import argparse

import numpy as np
from PIL import Image, ImageDraw
from scipy.ndimage import binary_dilation, label

W, H = 192, 208


def cut_cell(sheet, i):
    cw, ch = sheet.width // 3, sheet.height // 2
    x, y = i % 3 * cw, i // 3 * ch
    px = np.array(sheet.crop((x, y, x+cw, y+ch)).convert('RGBA'))
    alpha = px[:, :, 3]
    # Keep the continent connected to the character and its original soft
    # edge. Remove isolated min-alpha specks in the transparent gutters.
    labels, n = label(alpha > 32)
    sizes = np.bincount(labels.ravel())[1:]
    if n == 0 or max(sizes) < cw*ch*.14:
        raise ValueError(f'Pose {i + 1} has no isolated body mask')
    support = binary_dilation(labels == (1 + sizes.argmax()), iterations=3)
    alpha[~support | (alpha < 4)] = 0
    px[alpha == 0, :3] = 0
    tile = Image.fromarray(px)
    bbox = tile.getbbox(alpha_only=True)
    if bbox is None:
        raise ValueError(f'Empty pose {i + 1}')
    return tile.crop(bbox)


def execute(src, dst, proof):
    sheet = Image.open(src)
    if sheet.mode != 'RGBA' or sheet.width % 3 or sheet.height % 2:
        raise ValueError('Expected the transparent, three-column, two-row atlas')
    atlas = Image.new('RGBA', (6 * W, H))
    # All soles share the original pet baseline; the renderer owns airtime.
    for i, height in enumerate([183, 181, 181, 176, 177, 176]):
        tile = cut_cell(sheet, i)
        nw = min(174, round(tile.width * .465))
        tile = tile.resize((nw, height), Image.Resampling.LANCZOS)
        atlas.alpha_composite(tile, (i*W+(W-nw)//2, 197-height))
    atlas.save(dst, optimize=True)
    if proof:
        bg = Image.new('RGBA', (3*W, 2*H))
        for i in range(6):
            x, y = ((i % 3)*W, (i // 3)*H)
            ImageDraw.Draw(bg).rectangle((x,y,x+W,y+H), fill=((30, 35, 49, 255) if i%2==0 else (228, 229, 233, 255)))
            bg.alpha_composite(atlas.crop((i*W, 0, (i+1)*W, H)), (x,y))
        bg.save(proof)


if __name__ == '__main__':
    p = argparse.ArgumentParser()
    p.add_argument('input')
    p.add_argument('output')
    p.add_argument('--proof')
    a = p.parse_args()
    execute(a.input, a.output, a.proof)
