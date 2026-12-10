"""Bake standalone-only in-between poses by warping a single sprite per pose.

Requires NumPy, Pillow and SciPy only when regenerating the asset. Existing
frames are not modified. No temporal blend, painted shadow or second silhouette.
"""
from pathlib import Path
import argparse

import numpy as np
from PIL import Image, ImageDraw
from scipy.interpolate import RBFInterpolator
from scipy.ndimage import map_coordinates

W, H = 192, 208
# Artist-placed motion points, in atlas-cell pixels: mouth, dip at the part,
# and apex of the exterior black headband. Together with ray-sampled outer
# contours, these move the same features to the midpoint, not just the frame.
MOUTH = [(97,85),(118,92),(137,101),(143,109),(147,117),(142,127),(136,135),(128,145),
         (96,148),(87,145),(64,138),(54,131),(42,123),(45,113),(53,100),(66,92)]
PART = [(73,50),(84,50),(101,49),(113,58),(115,61),(118,71),(109,79),(106,86),
        (71,94),(55,94),(45,86),(45,79),(41,74),(42,66),(50,59),(65,51)]
BAND = [(95,23),(105,22),(111,24),(109,26),(113,30),(113,35),(111,41),(107,50),
        (99,48),(86,48),(85,43),(80,35),(83,32),(82,29),(90,25),(94,23)]
# Favor the cleaner original texture when two alternative half-way deformations
# are possible. The resulting geometry targets identical half-way anchors.
BASE = [0,1,2,3,4,5,6,8,8,10,10,11,12,13,14,0]

def landmarks(p, i):
    alpha = p[:,:,3]
    center = np.array([96., 96.])
    # Hit the unclipped upper outline left-to-right, including the widest hair.
    rho = np.linspace(0, 115, 461)
    pts = []
    for deg in np.linspace(-107, 107, 17):
        a = np.radians(deg)
        x, y = (center + rho[:, None] * np.array([np.sin(a), -np.cos(a)])).T
        hit = map_coordinates(alpha, (y,x), order=1, mode='constant') >= 128
        j = np.flatnonzero(hit)[-1]
        pts.append((x[j],y[j]))
    pts += [MOUTH[i],PART[i],BAND[i]]
    # Fixed collar and torso. Boundary pins avoid extrapolation at the raster edges.
    pts += [(x,y) for y in [152, 190] for x in [39,76,116,154]]
    pts += [(x,y) for y in [0,75,152,207] for x in [0,191]]
    return np.array(pts)

def render(src, src_pts, dest_pts):
    yy, xx = np.mgrid[:H,:W].astype(float)
    rbf = RBFInterpolator(dest_pts, src_pts-dest_pts, smoothing=3.0, kernel='thin_plate_spline')
    dx, dy = rbf(np.column_stack((xx.ravel(), yy.ravel()))).reshape(H,W,2).transpose(2,0,1)
    # Almost all feet and cape pixels are identical. Keep them literally still.
    fade = np.clip((157-yy)/11, 0, 1)
    fade = fade*fade*(3-2*fade)
    sx, sy = xx+dx*fade, yy+dy*fade
    rgba = src.astype(float)/255
    alpha = rgba[:,:,3:4].copy()
    rgba[:,:,:3] *= alpha
    sampled = np.stack([map_coordinates(rgba[:,:,j], (sy,sx), order=1, mode='constant') for j in range(4)],axis=2)
    # Warp in premultiplied space, then encode ordinary PNG RGBA.
    alpha = sampled[:,:,3:4]
    sampled[:,:,:3] = np.divide(sampled[:,:,:3],alpha,out=np.zeros_like(sampled[:,:,:3]),where=alpha>1e-6)
    return np.rint(sampled.clip(0,1)*255).astype('uint8')

def build(path):
    atlas = np.asarray(Image.open(path).convert('RGBA'))
    keys = [atlas[(9+i//8)*H:(10+i//8)*H, i%8*W:(i%8+1)*W].copy() for i in range(16)]
    points = [landmarks(p,i) for i,p in enumerate(keys)]
    middles = []
    for i,a in enumerate(BASE):
        j = (i+1)%16
        target = (points[i]+points[j])*.5
        assert a in (i,j)
        middles.append(render(keys[a],points[a],target))
    return keys, middles

def main():
    ap = argparse.ArgumentParser()
    root = Path(__file__).resolve().parent.parent
    ap.add_argument('--key-atlas', type=Path, default=root/'assets/2b-sprites.png')
    ap.add_argument('--out', type=Path, default=root/'assets/2b-gaze-inbetweens.png')
    ap.add_argument('--proof', type=Path)
    args=ap.parse_args()
    keys, mids = build(args.key_atlas)
    strip = Image.new('RGBA',(W*8,H*2))
    for i,p in enumerate(mids):
        strip.paste(Image.fromarray(p),(i%8*W,i//8*H))
    strip.save(args.out,optimize=True)
    if args.proof:
        args.proof.mkdir(parents=True,exist_ok=True)
        for canvas in range(2):
            sheet=Image.new('RGB',(3*W,4*(H+22)),'#bdb7c0')
            d=ImageDraw.Draw(sheet)
            for i in range(canvas*8,(canvas+1)*8):
                if i%8>=4:
                    break
                y=(i%4)*(H+22)
                for k,p in enumerate((keys[i],mids[i],keys[(i+1)%16])):
                    f=Image.fromarray(p)
                    sheet.paste(f,(k*W,y),f)
                    d.text((k*W+8,y+H),f'{(i+k/2)*22.5:g}',fill='black')
            sheet.save(args.proof/f'proof-{canvas*2}.png')
            sheet=Image.new('RGB',(3*W,4*(H+22)),'#bdb7c0')
            d=ImageDraw.Draw(sheet)
            for i in range(canvas*8+4,(canvas+1)*8):
                y=(i%4)*(H+22)
                for k,p in enumerate((keys[i],mids[i],keys[(i+1)%16])):
                    f=Image.fromarray(p)
                    sheet.paste(f,(k*W,y),f)
                    d.text((k*W+8,y+H),f'{(i+k/2)*22.5:g}',fill='black')
            sheet.save(args.proof/f'proof-{canvas*2+1}.png')

if __name__=='__main__':
    main()
