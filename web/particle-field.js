import * as THREE from 'three';

const EMPTY_FIELD = Object.freeze({destroy() {}, setEffect() {}});

function colorAttribute(colors) {
  const values = new Float32Array(colors.length * 3);
  colors.forEach((color, index) => color.toArray(values, index * 3));
  return new THREE.BufferAttribute(values, 3);
}

function randomColor(palette) {
  return new THREE.Color(palette[Math.floor(Math.random() * palette.length)]);
}

function createStarGeometry(count) {
  const positions = new Float32Array(count * 3);
  const seeds = new Float32Array(count);
  const sizes = new Float32Array(count);
  const strengths = new Float32Array(count);
  const colors = [];
  const palette = ['#ffffff', '#ffffff', '#f1f4ff', '#e3ebff', '#fff0df'];

  for (let index = 0; index < count; index += 1) {
    const offset = index * 3;
    const sizeSeed = Math.random();
    positions[offset] = Math.random() * 2.5 - 1.25;
    positions[offset + 1] = Math.random() * 1.82 - 0.91;
    positions[offset + 2] = Math.random();
    seeds[index] = Math.random();
    sizes[index] = 0.72 + Math.pow(sizeSeed, 5) * 2.8;
    strengths[index] = 0.38 + Math.random() * 0.58;
    colors.push(randomColor(palette));
  }

  const geometry = new THREE.BufferGeometry();
  geometry.setAttribute('position', new THREE.BufferAttribute(positions, 3));
  geometry.setAttribute('aSeed', new THREE.BufferAttribute(seeds, 1));
  geometry.setAttribute('aSize', new THREE.BufferAttribute(sizes, 1));
  geometry.setAttribute('aStrength', new THREE.BufferAttribute(strengths, 1));
  geometry.setAttribute('aColor', colorAttribute(colors));
  return geometry;
}

function createStarMaterial() {
  return new THREE.ShaderMaterial({
    transparent: true,
    depthTest: false,
    depthWrite: false,
    blending: THREE.NormalBlending,
    uniforms: {
      uTime: {value: 0},
      uWorldSize: {value: new THREE.Vector2(1, 1)},
      uPixelRatio: {value: 1},
      uDrag: {value: 0},
      uMotion: {value: 1},
      uBrightness: {value: 0.8}
    },
    vertexShader: `
      attribute float aSeed;
      attribute float aSize;
      attribute float aStrength;
      attribute vec3 aColor;
      uniform float uTime;
      uniform vec2 uWorldSize;
      uniform float uPixelRatio;
      uniform float uDrag;
      uniform float uMotion;
      uniform float uBrightness;
      varying float vAlpha;
      varying vec3 vColor;

      void main() {
        float layer = position.z;
        float motionTime = uTime * uMotion;
        float direction = fract(aSeed * 8.73 + layer * 0.41) * 6.28318;
        float speed = mix(0.004, 0.014, fract(aSeed * 17.31));
        vec2 normalized = position.xy + vec2(cos(direction), sin(direction)) * motionTime * speed;
        vec2 bounds = vec2(1.3, 0.96);
        normalized = mod(normalized + bounds, bounds * 2.0) - bounds;
        normalized += vec2(
          sin(motionTime * 0.17 + aSeed * 32.0),
          cos(motionTime * 0.14 + aSeed * 27.0)
        ) * 0.006;
        vec3 worldPosition = vec3(
          normalized.x * uWorldSize.x * 0.54,
          normalized.y * uWorldSize.y * 0.52,
          mix(-80.0, -900.0, layer)
        );
        worldPosition.x += uDrag * mix(0.22, 0.05, layer);
        vec4 viewPosition = modelViewMatrix * vec4(worldPosition, 1.0);
        float twinkle = 0.72 + sin(motionTime * mix(1.1, 2.7, aSeed) + aSeed * 45.0) * 0.28;
        gl_PointSize = max(1.0, aSize * uPixelRatio * mix(1.0, 0.55, layer));
        gl_Position = projectionMatrix * viewPosition;
        vAlpha = aStrength * twinkle * uBrightness;
        vColor = aColor;
      }
    `,
    fragmentShader: `
      varying float vAlpha;
      varying vec3 vColor;
      void main() {
        float distanceToCenter = length(gl_PointCoord - vec2(0.5));
        float alpha = (1.0 - smoothstep(0.38, 0.5, distanceToCenter)) * vAlpha;
        if (alpha < 0.01) discard;
        gl_FragColor = vec4(vColor, alpha);
      }
    `
  });
}

export function createDeviceSignalField({container, camera, getState}) {
  if (!container || !camera || typeof getState !== 'function') return EMPTY_FIELD;
  let renderer;
  try {
    renderer = new THREE.WebGLRenderer({alpha: false, antialias: false, powerPreference: 'low-power'});
  } catch (error) {
    console.warn('[EasyPhone] Particle effects are unavailable.', error);
    return EMPTY_FIELD;
  }

  const reducedMotionQuery = window.matchMedia('(prefers-reduced-motion: reduce)');
  const coarsePointerQuery = window.matchMedia('(pointer: coarse)');
  const scene = new THREE.Scene();
  const fieldCamera = camera.clone();
  const geometry = createStarGeometry(coarsePointerQuery.matches ? 1000 : 2100);
  const material = createStarMaterial();
  const stars = new THREE.Points(geometry, material);
  stars.frustumCulled = false;
  scene.add(stars);

  const canvas = renderer.domElement;
  canvas.className = 'device-signal-field';
  canvas.setAttribute('aria-hidden', 'true');
  Object.assign(canvas.style, {
    position: 'absolute', inset: '0', width: '100%', height: '100%',
    pointerEvents: 'none', zIndex: '0', background: '#000000'
  });
  container.insertBefore(canvas, container.firstChild);
  renderer.setClearColor(0x000000, 1);
  if ('outputColorSpace' in renderer) renderer.outputColorSpace = THREE.SRGBColorSpace;

  let animationFrame = 0;
  let destroyed = false;
  let lastFrameTime = 0;
  let lastTick = performance.now();
  let brightness = 1.18;

  function resize() {
    const width = Math.max(1, container.clientWidth);
    const height = Math.max(1, container.clientHeight);
    const pixelRatio = Math.min(window.devicePixelRatio || 1, coarsePointerQuery.matches ? 1 : 1.25);
    renderer.setPixelRatio(pixelRatio);
    renderer.setSize(width, height, false);
    fieldCamera.aspect = width / height;
    fieldCamera.position.z = height / (2 * Math.tan(THREE.MathUtils.degToRad(fieldCamera.fov) / 2));
    fieldCamera.updateProjectionMatrix();
    material.uniforms.uWorldSize.value.set(width, height);
    material.uniforms.uPixelRatio.value = pixelRatio;
  }

  function render(now) {
    if (destroyed) return;
    animationFrame = requestAnimationFrame(render);
    if (document.hidden) return;
    const state = getState() || {};
    const reducedMotion = reducedMotionQuery.matches;
    const framesPerSecond = reducedMotion ? 8 : (state.dragging || state.scanning ? 60 : 30);
    if (now - lastFrameTime < 1000 / framesPerSecond) return;
    const delta = Math.min(0.1, Math.max(0, (now - lastTick) / 1000));
    lastTick = now;
    lastFrameTime = now;
    const targetBrightness = state.scanning ? 1.35 : (state.streaming ? 1.26 : 1.18);
    brightness += (targetBrightness - brightness) * 0.06;
    material.uniforms.uTime.value += delta;
    material.uniforms.uDrag.value = Number(state.dragOffset) || 0;
    material.uniforms.uMotion.value = reducedMotion ? 0.08 : 1;
    material.uniforms.uBrightness.value = brightness;
    renderer.render(scene, fieldCamera);
  }

  const resizeObserver = typeof ResizeObserver === 'function' ? new ResizeObserver(resize) : null;
  if (resizeObserver) resizeObserver.observe(container);
  else window.addEventListener('resize', resize);
  resize();
  animationFrame = requestAnimationFrame(render);

  function destroy() {
    if (destroyed) return;
    destroyed = true;
    cancelAnimationFrame(animationFrame);
    if (resizeObserver) resizeObserver.disconnect();
    else window.removeEventListener('resize', resize);
    geometry.dispose();
    material.dispose();
    renderer.dispose();
    canvas.remove();
  }

  window.addEventListener('beforeunload', destroy, {once: true});
  return {destroy, setEffect() {}};
}
