"""Bake 32 transparent PNG frames from the original Pod 042 painting.

Each frame inversely maps a single source image; two separately masked joint rotations
move the long manipulators and their claws while the housing remains fixed.
At runtime the app uses these bitmaps, not an SVG/icon or frame blending.
"""
from pathlib import Path
import argparse

import numpy as np
from PIL import Image
from scipy.ndimage import distance_transform_edt, label, map_coordinates

CELL_W, CELL_H, COLS, ROWS = 144, 224, 8, 4

def ease(x):
    x = np.clip(x,0,1)
    return x*x*(3-2*x)

def inv_rot(xs, ys, cx, cy, angle):
    c, s = np.cos(angle), np.sin(angle)
    return cx+(xs-cx)*c+(ys-cy)*s, cy-(xs-cx)*s+(ys-cy)*c

def separate(src):
    # Below this scan line, the alpha separates into four components:
    # two long manipulators and two short claws. The upper assembly
    # remains the original unedited bitmap. Include antialiased pixels on
    # the closest side of each component boundary.
    cut=390
    keys,n=label(src[cut:,:,3]>=24,np.ones((3,3)))
    closest=distance_transform_edt(keys==0, return_distances=False, return_indices=True)
    nearest=keys[tuple(closest)]
    counts=np.bincount(keys.ravel())
    counts[0]=0
    arms=sorted(np.argsort(counts)[-2:],key=lambda i: np.where(keys==i)[1].mean())
    raw=src.astype(np.float32)/255
    raw[:,:,:3]*=raw[:,:,3:4]
    body=raw.copy()
    layers=[]
    for component in arms:
        raster=np.zeros_like(raw)
        where=nearest==component
        raster[cut:][where]=raw[cut:][where]
        body[cut:][where]=0
        layers.append(raster)
    return body,layers

def sample(src,sx,sy):
    return np.stack([map_coordinates(src[:,:,c],(sy,sx),order=1,mode='constant') for c in range(4)],axis=2)

def warp(body, arms, phase):
    yy,xx=np.mgrid[-9:611, -40:360].astype(float)
    out=sample(body,xx,yy)
    for sprite,(px,py,degrees) in zip(arms,[(146.,390.,15*np.sin(phase)),(285.,390.,-13.5*np.sin(phase+.35))]):
        # Ease rotation out of the fixed joint; the entire lower arm
        # moves together so there are no torn-off gripper pixels.
        angle=np.radians(degrees)*ease((yy-py)/61.)
        sx,sy=inv_rot(xx,yy,px,py,angle)
        piece=sample(sprite,sx,sy)
        out=piece + out*(1-piece[:,:,3:4])
    alpha=out[:,:,3:4]
    out[:,:,:3]=np.divide(out[:,:,:3],alpha,out=np.zeros_like(out[:,:,:3]),where=alpha>1e-5)
    return Image.fromarray(np.rint(out.clip(0,1)*255).astype('uint8'))

def run(src, dst, proof):
    im = Image.open(src).convert('RGBA')
    if im.size!=(320,580):
        raise ValueError('expected the approved 320×580 Pod source')
    body,arms=separate(np.asarray(im))
    sheet=Image.new('RGBA',(CELL_W*COLS,CELL_H*ROWS))
    for i in range(COLS*ROWS):
        warped=warp(body,arms,2*np.pi*i/(COLS*ROWS))
        if proof and i in (0,8,16,24):
            warped.save(proof/f'phase-{i:02}.png')
        sheet.paste(warped.resize((CELL_W,CELL_H),Image.Resampling.LANCZOS),
                    (i%COLS*CELL_W,i//COLS*CELL_H))
    sheet.save(dst,optimize=True)

if __name__=='__main__':
    root=Path(__file__).resolve().parent.parent
    ap=argparse.ArgumentParser()
    ap.add_argument('--source',type=Path,default=root/'assets/pod042.png')
    ap.add_argument('--output',type=Path,default=root/'assets/pod042-motion.png')
    ap.add_argument('--proof',type=Path)
    args=ap.parse_args()
    run(args.source,args.output,args.proof)
