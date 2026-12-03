package com.mirrhub.capture;

import java.io.FileDescriptor;
import java.io.FileOutputStream;
import java.lang.reflect.Field;
import java.lang.reflect.Method;
import java.lang.reflect.Modifier;
import java.nio.ByteBuffer;
import java.util.ArrayList;
import java.util.Collections;
import java.util.Comparator;
import java.util.HashSet;
import java.util.List;
import java.util.Set;

/**
 * Small shell-launched Android capture process. It mirrors the default display
 * onto a MediaCodec input surface and writes the encoded Annex-B stream to stdout.
 */
public final class Main {
    private static final String TAG = "MirrHubCapture";
    private static final String MIME_AVC = "video/avc";
    private static final int COLOR_FORMAT_SURFACE = 0x7f000789;
    private static final int INFO_TRY_AGAIN_LATER = -1;
    private static final int INFO_OUTPUT_FORMAT_CHANGED = -2;
    private static final int INFO_OUTPUT_BUFFERS_CHANGED = -3;
    private static final int FLAG_KEY_FRAME = 1;
    private static final int FLAG_CODEC_CONFIG = 2;
    private static final int FLAG_AUDIO = 1 << 30;
    private static final int FLAG_AUDIO_ERROR = 1 << 29;
    private static final byte[] ANNEX_B_START_CODE = new byte[] {0, 0, 0, 1};
    private static Object shellContext;
    private static volatile Object activeVideoCodec;

    private static final class VideoSize {
        final int width;
        final int height;

        VideoSize(int width, int height) {
            this.width = width;
            this.height = height;
        }
    }

    private static final class EncoderConfig {
        final Object codec;
        final int width;
        final int height;
        final int frameRate;
        final String name;

        EncoderConfig(Object codec, int width, int height, int frameRate, String name) {
            this.codec = codec;
            this.width = width;
            this.height = height;
            this.frameRate = frameRate;
            this.name = name;
        }
    }

    private Main() {
    }

    public static void main(String[] args) {
        try {
            if (args.length == 1 && "--inspect-platform".equals(args[0])) {
                inspectPlatform();
                return;
            }
            if (args.length != 8) {
                throw new IllegalArgumentException("expected source width, source height, layer stack, output width, output height, bitrate, max fps, audio enabled");
            }
            int sourceWidth = positive(args[0], "source width");
            int sourceHeight = positive(args[1], "source height");
            int layerStack = Integer.parseInt(args[2]);
            int outputWidth = positive(args[3], "output width");
            int outputHeight = positive(args[4], "output height");
            int bitrate = positive(args[5], "bitrate");
            int maxFps = nonNegative(args[6], "max fps");
            boolean audioEnabled = Boolean.parseBoolean(args[7]);
            Class.forName("android.os.Looper").getMethod("prepare").invoke(null);
            capture(sourceWidth, sourceHeight, layerStack, outputWidth, outputHeight, bitrate, maxFps, audioEnabled);
        } catch (Throwable error) {
            System.err.println(TAG + ": capture failed: " + error);
            error.printStackTrace(System.err);
            System.err.flush();
            System.exit(1);
        }
    }

    private static void inspectPlatform() throws Exception {
        Class<?> surfaceControl = Class.forName("android.view.SurfaceControl");
        for (Method method : surfaceControl.getDeclaredMethods()) {
            String name = method.getName();
            if ("createDisplay".equals(name) || "setDisplaySurface".equals(name)
                    || "setDisplayProjection".equals(name) || "setDisplayLayerStack".equals(name)
                    || "destroyDisplay".equals(name) || "openTransaction".equals(name)
                    || "closeTransaction".equals(name)) {
                StringBuilder signature = new StringBuilder(Modifier.toString(method.getModifiers()));
                signature.append(' ').append(method.getReturnType().getName()).append(' ')
                        .append(name).append('(');
                Class<?>[] parameters = method.getParameterTypes();
                for (int i = 0; i < parameters.length; i++) {
                    if (i > 0) {
                        signature.append(", ");
                    }
                    signature.append(parameters[i].getName());
                }
                System.err.println(signature.append(')'));
            }
        }
        Class<?> displayManagerGlobal = Class.forName("android.hardware.display.DisplayManagerGlobal");
        for (Method method : displayManagerGlobal.getDeclaredMethods()) {
            if ("createVirtualDisplay".equals(method.getName())) {
                StringBuilder signature = new StringBuilder(Modifier.toString(method.getModifiers()));
                signature.append(' ').append(method.getReturnType().getName()).append(' ')
                        .append(method.getName()).append('(');
                Class<?>[] parameters = method.getParameterTypes();
                for (int i = 0; i < parameters.length; i++) {
                    if (i > 0) {
                        signature.append(", ");
                    }
                    signature.append(parameters[i].getName());
                }
                System.err.println(signature.append(')'));
            }
        }
    }

    private static int positive(String value, String name) {
        int parsed = Integer.parseInt(value);
        if (parsed <= 0) {
            throw new IllegalArgumentException(name + " must be positive");
        }
        return parsed;
    }

    private static int nonNegative(String value, String name) {
        int parsed = Integer.parseInt(value);
        if (parsed < 0) {
            throw new IllegalArgumentException(name + " must not be negative");
        }
        return parsed;
    }

    private static void capture(int sourceWidth, int sourceHeight, int layerStack,
            int outputWidth, int outputHeight, int bitrate, int maxFps, boolean audioEnabled) throws Exception {
        Object codec = null;
        Object inputSurface = null;
        Object displayToken = null;
        Object virtualDisplay = null;
        DisplayWatcher displayWatcher = null;
        Object audioRecorder = null;
        Thread audioThread = null;
        java.util.concurrent.atomic.AtomicBoolean audioRunning = new java.util.concurrent.atomic.AtomicBoolean(false);
        boolean codecStarted = false;
        FileOutputStream videoOutput = new FileOutputStream(FileDescriptor.out);
        try {
            Object context = getShellContext();
            new Control(context, sourceWidth, sourceHeight, videoOutput).start(Thread.currentThread());
            Class<?> codecClass = Class.forName("android.media.MediaCodec");
            Class<?> formatClass = Class.forName("android.media.MediaFormat");
            Class<?> surfaceClass = Class.forName("android.view.Surface");
            Class<?> binderClass = Class.forName("android.os.IBinder");
            Class<?> rectClass = Class.forName("android.graphics.Rect");

            EncoderConfig encoder = configureEncoder(codecClass, formatClass, outputWidth, outputHeight, bitrate, maxFps);
            codec = encoder.codec;
            outputWidth = encoder.width;
            outputHeight = encoder.height;
            System.err.println(TAG + ": selected encoder " + encoder.name + " at " + outputWidth + "x"
                    + outputHeight + " @ " + encoder.frameRate + " fps (ADB display " + sourceWidth + "x"
                    + sourceHeight + ")");
            System.err.flush();
            inputSurface = codecClass.getMethod("createInputSurface").invoke(codec);

            Class<?> surfaceControl = Class.forName("android.view.SurfaceControl");
            try {
                virtualDisplay = createMirroringDisplay(outputWidth, outputHeight, inputSurface);
                if (virtualDisplay == null) {
                    throw new IllegalStateException("Android returned no virtual display");
                }
                System.err.println(TAG + ": using auto-mirroring virtual display API");
            } catch (Throwable displayManagerError) {
                try {
                    displayToken = surfaceControl.getMethod("createDisplay", String.class, boolean.class)
                            .invoke(null, "MirrHub", false);
                    Object sourceRect = rectClass.getConstructor(int.class, int.class, int.class, int.class)
                            .newInstance(0, 0, sourceWidth, sourceHeight);
                    Object outputRect = rectClass.getConstructor(int.class, int.class, int.class, int.class)
                            .newInstance(0, 0, outputWidth, outputHeight);

                    surfaceControl.getMethod("openTransaction").invoke(null);
                    try {
                        surfaceControl.getMethod("setDisplaySurface", binderClass, surfaceClass)
                                .invoke(null, displayToken, inputSurface);
                        surfaceControl.getMethod("setDisplayProjection", binderClass, int.class, rectClass, rectClass)
                                .invoke(null, displayToken, 0, sourceRect, outputRect);
                        surfaceControl.getMethod("setDisplayLayerStack", binderClass, int.class)
                                .invoke(null, displayToken, layerStack);
                    } finally {
                        surfaceControl.getMethod("closeTransaction").invoke(null);
                    }
                    System.err.println(TAG + ": using SurfaceControl display API");
                } catch (Throwable surfaceControlError) {
                    surfaceControlError.addSuppressed(displayManagerError);
                    throw new IllegalStateException("neither virtual display nor SurfaceControl capture is available", surfaceControlError);
                }
            }

            codecClass.getMethod("start").invoke(codec);
            codecStarted = true;
            activeVideoCodec = codec;
            displayWatcher = new DisplayWatcher(context, videoOutput, sourceWidth, sourceHeight);
            try {
                displayWatcher.start();
                System.err.println(TAG + ": display-change listener ready");
            } catch (Throwable watcherError) {
                System.err.println(TAG + ": display-change listener unavailable: " + rootCause(watcherError));
                displayWatcher.close();
                displayWatcher = null;
            }
            System.err.println(TAG + ": capture started " + sourceWidth + "x" + sourceHeight
                    + " -> " + outputWidth + "x" + outputHeight + " @ " + bitrate
                    + " bps, maxFps=" + maxFps);
            System.err.flush();
            if (audioEnabled) {
                try {
                    audioRecorder = startAudioCapture();
                    final Object recorder = audioRecorder;
                    audioThread = new Thread(() -> drainAudio(recorder, videoOutput, audioRunning), "MirrHubAudioCapture");
                    audioThread.setDaemon(true);
                    audioRunning.set(true);
                    audioThread.start();
                } catch (Throwable audioError) {
                    System.err.println(TAG + ": audio capture unavailable: " + rootCause(audioError));
                    System.err.flush();
                    writeAudioError(videoOutput, audioError);
                }
            }
            drain(codecClass, codec, videoOutput);
        } finally {
            audioRunning.set(false);
            if (audioRecorder != null) {
                try {
                    audioRecorder.getClass().getMethod("stop").invoke(audioRecorder);
                } catch (Throwable ignored) {
                    // The recording thread may already have stopped.
                }
            }
            if (audioThread != null) {
                try {
                    audioThread.join(1000);
                } catch (InterruptedException ignored) {
                    Thread.currentThread().interrupt();
                }
            }
            if (audioRecorder != null) {
                try {
                    audioRecorder.getClass().getMethod("release").invoke(audioRecorder);
                } catch (Throwable error) {
                    System.err.println(TAG + ": audio recorder cleanup failed: " + error);
                }
            }
            if (displayWatcher != null) {
                displayWatcher.close();
            }
            if (virtualDisplay != null) {
                try {
                    virtualDisplay.getClass().getMethod("release").invoke(virtualDisplay);
                } catch (Throwable error) {
                    System.err.println(TAG + ": virtual display cleanup failed: " + error);
                }
            } else if (displayToken != null) {
                try {
                    Class.forName("android.view.SurfaceControl")
                            .getMethod("destroyDisplay", Class.forName("android.os.IBinder"))
                            .invoke(null, displayToken);
                } catch (Throwable error) {
                    System.err.println(TAG + ": display cleanup failed: " + error);
                }
            }
            if (inputSurface != null) {
                try {
                    inputSurface.getClass().getMethod("release").invoke(inputSurface);
                } catch (Throwable ignored) {
                    // The codec release below also releases its input surface.
                }
            }
            if (codec != null) {
                if (activeVideoCodec == codec) {
                    activeVideoCodec = null;
                }
                if (codecStarted) {
                    try {
                        codec.getClass().getMethod("stop").invoke(codec);
                    } catch (Throwable ignored) {
                        // A stopped or failed codec needs release only.
                    }
                }
                try {
                    codec.getClass().getMethod("release").invoke(codec);
                } catch (Throwable error) {
                    System.err.println(TAG + ": codec cleanup failed: " + error);
                }
            }
            videoOutput.flush();
        }
    }

    static void requestKeyFrame() throws Exception {
        Object codec = activeVideoCodec;
        if (codec == null) {
            throw new IllegalStateException("video encoder is not ready");
        }
        Class<?> bundleClass = Class.forName("android.os.Bundle");
        Object parameters = bundleClass.getConstructor().newInstance();
        bundleClass.getMethod("putInt", String.class, int.class)
                .invoke(parameters, "request-sync", 0);
        codec.getClass().getMethod("setParameters", bundleClass).invoke(codec, parameters);
    }

    private static Object startAudioCapture() throws Exception {
        Class<?> audioRecordClass = Class.forName("android.media.AudioRecord");
        Method getMinBufferSize = audioRecordClass.getMethod("getMinBufferSize", int.class, int.class, int.class);
        int sampleRate = 48000;
        int stereoInput = 12; // AudioFormat.CHANNEL_IN_STEREO
        int pcm16 = 2; // AudioFormat.ENCODING_PCM_16BIT
        int minBuffer = (Integer) getMinBufferSize.invoke(null, sampleRate, stereoInput, pcm16);
        if (minBuffer <= 0) {
            throw new IllegalStateException("Android REMOTE_SUBMIX does not support 48 kHz stereo PCM");
        }
        int bufferSize = Math.max(minBuffer, sampleRate * 2 / 5);
        Object recorder = audioRecordClass.getConstructor(int.class, int.class, int.class, int.class, int.class)
                .newInstance(8, sampleRate, stereoInput, pcm16, bufferSize); // REMOTE_SUBMIX
        int initialized = audioRecordClass.getField("STATE_INITIALIZED").getInt(null);
        if ((Integer) audioRecordClass.getMethod("getState").invoke(recorder) != initialized) {
            audioRecordClass.getMethod("release").invoke(recorder);
            throw new IllegalStateException("Android REMOTE_SUBMIX AudioRecord did not initialize; shell audio-capture permission may be unavailable");
        }
        try {
            audioRecordClass.getMethod("startRecording").invoke(recorder);
            int recording = audioRecordClass.getField("RECORDSTATE_RECORDING").getInt(null);
            if ((Integer) audioRecordClass.getMethod("getRecordingState").invoke(recorder) != recording) {
                throw new IllegalStateException("Android REMOTE_SUBMIX audio recording did not start");
            }
        } catch (Throwable error) {
            try {
                audioRecordClass.getMethod("release").invoke(recorder);
            } catch (Throwable ignored) {
                // Preserve the original startup error.
            }
            throw error;
        }
        System.err.println(TAG + ": capturing device playback through Android REMOTE_SUBMIX at 48 kHz stereo");
        System.err.flush();
        return recorder;
    }

    private static void drainAudio(Object recorder, FileOutputStream output,
            java.util.concurrent.atomic.AtomicBoolean running) {
        final int sampleRate = 48000;
        final int channelCount = 2;
        final int samplesPerPacket = 960;
        byte[] bytes = new byte[samplesPerPacket * channelCount * 2];
        long samplesWritten = 0;
        try {
            Method read = recorder.getClass().getMethod("read", byte[].class, int.class, int.class);
            while (running.get()) {
                int count = (Integer) read.invoke(recorder, bytes, 0, bytes.length);
                if (count <= 0) {
                    if (!running.get()) {
                        return;
                    }
                    throw new IllegalStateException("Android REMOTE_SUBMIX AudioRecord.read returned " + count);
                }
                count -= count % (channelCount * 2);
                if (count == 0) {
                    continue;
                }
                byte[] packet = new byte[count];
                System.arraycopy(bytes, 0, packet, 0, count);
                long ptsUs = samplesWritten * 1000000L / sampleRate;
                samplesWritten += count / (channelCount * 2);
                ByteBuffer header = ByteBuffer.allocate(16);
                header.putInt(packet.length);
                header.putLong(ptsUs);
                header.putInt(FLAG_AUDIO);
                synchronized (output) {
                    output.write(header.array());
                    output.write(packet);
                    output.flush();
                }
            }
        } catch (Throwable error) {
            if (running.get()) {
                System.err.println(TAG + ": audio capture failed: " + rootCause(error));
                System.err.flush();
                try {
                    recorder.getClass().getMethod("stop").invoke(recorder);
                } catch (Throwable ignored) {
                    // Stopping may race with teardown.
                }
                writeAudioError(output, error);
                running.set(false);
            }
        }
    }

    private static void writeAudioError(FileOutputStream output, Throwable error) {
        try {
            byte[] message = String.valueOf(rootCause(error)).getBytes("UTF-8");
            ByteBuffer header = ByteBuffer.allocate(16);
            header.putInt(message.length);
            header.putLong(0L);
            header.putInt(FLAG_AUDIO_ERROR);
            synchronized (output) {
                output.write(header.array());
                output.write(message);
                output.flush();
            }
        } catch (Throwable ignored) {
            // The helper diagnostics still contain the original audio error.
        }
    }

    private static EncoderConfig configureEncoder(Class<?> codecClass, Class<?> formatClass,
            int targetWidth, int targetHeight, int bitrate, int maxFps) throws Exception {
        List<VideoSize> sizes = candidateSizes(targetWidth, targetHeight);
        int[] frameRates = candidateFrameRates(maxFps);
        List<String> unreportedNames = new ArrayList<String>();

        try {
            Class<?> listClass = Class.forName("android.media.MediaCodecList");
            int allCodecs = listClass.getField("ALL_CODECS").getInt(null);
            Object codecList = listClass.getConstructor(int.class).newInstance(allCodecs);
            Object infos = listClass.getMethod("getCodecInfos").invoke(codecList);
            int count = java.lang.reflect.Array.getLength(infos);
            List<Object> encoderInfos = new ArrayList<Object>();
            Set<String> seenEncoderNames = new HashSet<String>();
            for (int i = 0; i < count; i++) {
                Object info = java.lang.reflect.Array.get(infos, i);
                if (!((Boolean) info.getClass().getMethod("isEncoder").invoke(info)).booleanValue()) {
                    continue;
                }
                String[] types = (String[]) info.getClass().getMethod("getSupportedTypes").invoke(info);
                boolean supportsAVC = false;
                for (String type : types) {
                    if (MIME_AVC.equalsIgnoreCase(type)) {
                        supportsAVC = true;
                        break;
                    }
                }
                if (!supportsAVC) {
                    continue;
                }
                String encoderName = (String) info.getClass().getMethod("getName").invoke(info);
                if (seenEncoderNames.add(encoderName)) {
                    encoderInfos.add(info);
                }
            }
            Collections.sort(encoderInfos, new Comparator<Object>() {
                @Override
                public int compare(Object left, Object right) {
                    return Integer.compare(encoderPriority(left), encoderPriority(right));
                }
            });

            for (Object info : encoderInfos) {
                String name = (String) info.getClass().getMethod("getName").invoke(info);
                Object videoCapabilities = null;
                try {
                    Object capabilities = info.getClass().getMethod("getCapabilitiesForType", String.class)
                            .invoke(info, MIME_AVC);
                    videoCapabilities = capabilities.getClass().getMethod("getVideoCapabilities").invoke(capabilities);
                } catch (Throwable error) {
                    System.err.println(TAG + ": could not query AVC capabilities for " + name + ": " + rootCause(error));
                }
                if (videoCapabilities == null) {
                    for (int frameRate : frameRates) {
                        for (VideoSize size : sizes) {
                            EncoderConfig configured = tryConfigureEncoder(codecClass, formatClass, name,
                                    size, frameRate, bitrate);
                            if (configured != null) {
                                return configured;
                            }
                        }
                    }
                } else {
                    boolean reportedSupportedSize = false;
                    Method supportsSize = videoCapabilities.getClass().getMethod(
                            "areSizeAndRateSupported", int.class, int.class, double.class);
                    for (int frameRate : frameRates) {
                        for (VideoSize size : sizes) {
                            boolean supported = ((Boolean) supportsSize.invoke(videoCapabilities,
                                    size.width, size.height, (double) frameRate)).booleanValue();
                            if (!supported) {
                                continue;
                            }
                            reportedSupportedSize = true;
                            EncoderConfig configured = tryConfigureEncoder(codecClass, formatClass, name,
                                    size, frameRate, bitrate);
                            if (configured != null) {
                                return configured;
                            }
                        }
                    }
                    if (!reportedSupportedSize) {
                        System.err.println(TAG + ": codec " + name
                                + " reports no supported AVC size/rate in the requested range; trying conservative sizes anyway");
                        for (int frameRate : frameRates) {
                            for (VideoSize size : sizes) {
                                EncoderConfig configured = tryConfigureEncoder(codecClass, formatClass, name,
                                        size, frameRate, bitrate);
                                if (configured != null) {
                                    return configured;
                                }
                            }
                        }
                    }
                }
            }
        } catch (Throwable error) {
            System.err.println(TAG + ": AVC capability enumeration unavailable: " + rootCause(error));
            if (unreportedNames.isEmpty()) {
                unreportedNames.add("<default>");
            }
        }

        for (String name : unreportedNames) {
            for (int frameRate : frameRates) {
                for (VideoSize size : sizes) {
                    EncoderConfig configured = tryConfigureEncoder(codecClass, formatClass, name,
                            size, frameRate, bitrate);
                    if (configured != null) {
                        return configured;
                    }
                }
            }
        }
        throw new IllegalStateException("no H.264 encoder accepted a supported size and frame rate (requested "
                + targetWidth + "x" + targetHeight + ", maxFps=" + maxFps + ")");
    }

    private static int encoderPriority(Object info) {
        try {
            String name = ((String) info.getClass().getMethod("getName").invoke(info)).toLowerCase();
            try {
                boolean hardware = ((Boolean) info.getClass().getMethod("isHardwareAccelerated").invoke(info))
                        .booleanValue();
                if (hardware) {
                    return 0;
                }
                boolean software = ((Boolean) info.getClass().getMethod("isSoftwareOnly").invoke(info))
                        .booleanValue();
                return software ? 2 : 1;
            } catch (NoSuchMethodException unavailableOnOlderAndroid) {
                return isKnownSoftwareEncoder(name) ? 2 : 0;
            }
        } catch (Throwable error) {
            return 1;
        }
    }

    private static boolean isKnownSoftwareEncoder(String name) {
        return name.startsWith("omx.google.") || name.startsWith("c2.android.")
                || name.startsWith("c2.google.");
    }

    private static EncoderConfig tryConfigureEncoder(Class<?> codecClass, Class<?> formatClass, String name,
            VideoSize size, int frameRate, int bitrate) {
        Object codec = null;
        try {
            if ("<default>".equals(name)) {
                codec = codecClass.getMethod("createEncoderByType", String.class).invoke(null, MIME_AVC);
            } else {
                codec = codecClass.getMethod("createByCodecName", String.class).invoke(null, name);
            }
            Object format = formatClass.getMethod("createVideoFormat", String.class, int.class, int.class)
                    .invoke(null, MIME_AVC, size.width, size.height);
            Method setInteger = formatClass.getMethod("setInteger", String.class, int.class);
            setInteger.invoke(format, "color-format", COLOR_FORMAT_SURFACE);
            setInteger.invoke(format, "bitrate", bitrate);
            setInteger.invoke(format, "frame-rate", frameRate);
            setInteger.invoke(format, "i-frame-interval", 1);
            int encodeFlag = codecClass.getField("CONFIGURE_FLAG_ENCODE").getInt(null);
            codecClass.getMethod("configure", formatClass, Class.forName("android.view.Surface"),
                    Class.forName("android.media.MediaCrypto"), int.class)
                    .invoke(codec, format, null, null, encodeFlag);
            return new EncoderConfig(codec, size.width, size.height, frameRate, name);
        } catch (Throwable error) {
            System.err.println(TAG + ": encoder " + name + " rejected " + size.width + "x" + size.height
                    + " @ " + frameRate + " fps: " + rootCause(error));
            if (codec != null) {
                try {
                    codecClass.getMethod("release").invoke(codec);
                } catch (Throwable ignored) {
                    // Continue trying the next reported codec configuration.
                }
            }
            return null;
        }
    }

    private static List<VideoSize> candidateSizes(int width, int height) {
        List<VideoSize> sizes = new ArrayList<VideoSize>();
        Set<String> seen = new HashSet<String>();
        double[] scales = new double[] {1.0, 0.9, 0.8, 0.75, 0.67, 0.6, 0.5, 0.4, 0.33, 0.25};
        for (double scale : scales) {
            int candidateWidth = ((int) Math.floor(width * scale)) & ~1;
            int candidateHeight = ((int) Math.floor(height * scale)) & ~1;
            if (candidateWidth < 2 || candidateHeight < 2) {
                continue;
            }
            String key = candidateWidth + "x" + candidateHeight;
            if (seen.add(key)) {
                sizes.add(new VideoSize(candidateWidth, candidateHeight));
            }
        }
        return sizes;
    }

    private static int[] candidateFrameRates(int maxFps) {
        int limit = maxFps > 0 ? Math.min(maxFps, 60) : 60;
        int[] common = new int[] {60, 30, 24, 15};
        List<Integer> rates = new ArrayList<Integer>();
        rates.add(Integer.valueOf(limit));
        for (int rate : common) {
            if (rate < limit) {
                rates.add(Integer.valueOf(rate));
            }
        }
        int[] result = new int[rates.size()];
        for (int i = 0; i < rates.size(); i++) {
            result[i] = rates.get(i).intValue();
        }
        return result;
    }

    private static Throwable rootCause(Throwable error) {
        Throwable cause = error;
        while (cause.getCause() != null && cause.getCause() != cause) {
            cause = cause.getCause();
        }
        return cause;
    }

    private static Object createMirroringDisplay(int width, int height, Object surface) throws Exception {
        Object context = getShellContext();
        Class<?> surfaceClass = Class.forName("android.view.Surface");
        try {
            Class<?> globalClass = Class.forName("android.hardware.display.DisplayManagerGlobal");
            Object global = globalClass.getDeclaredMethod("getInstance").invoke(null);
            Class<?> displayManagerClass = Class.forName("android.hardware.display.DisplayManager");
            Method mirror = displayManagerClass.getMethod("createVirtualDisplay", String.class,
                    int.class, int.class, int.class, surfaceClass);
            Object virtualDisplay = mirror.invoke(global, "MirrHub", width, height, 0, surface);
            System.err.println(TAG + ": using DisplayManager mirror-display API");
            return virtualDisplay;
        } catch (NoSuchMethodException unavailable) {
            System.err.println(TAG + ": legacy mirror-display overload unavailable; using config-based API");
        }

        Class<?> contextClass = Class.forName("android.content.Context");
        System.err.println(TAG + ": virtual display caller package="
                + contextClass.getMethod("getPackageName").invoke(context)
                + ", opPackage=" + contextClass.getMethod("getOpPackageName").invoke(context));

        Class<?> displayManagerClass = Class.forName("android.hardware.display.DisplayManager");
        java.lang.reflect.Constructor<?> constructor = displayManagerClass.getDeclaredConstructor(contextClass);
        constructor.setAccessible(true);
        Object displayManager = constructor.newInstance(context);
        Method create = displayManagerClass.getMethod("createVirtualDisplay", String.class,
                int.class, int.class, int.class, surfaceClass, int.class);
        int autoMirror = displayManagerClass.getField("VIRTUAL_DISPLAY_FLAG_AUTO_MIRROR").getInt(null);
        // AUTO_MIRROR captures the default display. The ordinary zero-flag virtual display
        // owns a new empty layer stack and produces a blank stream.
        return create.invoke(displayManager, "MirrHub", width, height, 160, surface, autoMirror);
    }

    static void normalizeShellAttribution(Object context) {
        try {
            Class<?> attributionClass = Class.forName("android.content.AttributionSource");
            Class<?> builderClass = Class.forName("android.content.AttributionSource$Builder");
            int shellUid = Class.forName("android.os.Process").getField("SHELL_UID").getInt(null);
            Object builder = builderClass.getConstructor(int.class).newInstance(shellUid);
            builderClass.getMethod("setPackageName", String.class).invoke(builder, "com.android.shell");
            Object attribution = builderClass.getMethod("build").invoke(builder);
            Class<?> current = context.getClass();
            while (current != null) {
                try {
                    Field field = current.getDeclaredField("mAttributionSource");
                    field.setAccessible(true);
                    field.set(context, attribution);
                    return;
                } catch (NoSuchFieldException ignored) {
                    current = current.getSuperclass();
                }
            }
            System.err.println(TAG + ": context has no attribution source field");
        } catch (Throwable error) {
            System.err.println(TAG + ": could not normalize shell attribution: " + error);
        }
    }

    private static Object prepareShellRuntime() throws Exception {
        Class<?> activityThreadClass = Class.forName("android.app.ActivityThread");
        java.lang.reflect.Constructor<?> activityThreadConstructor = activityThreadClass.getDeclaredConstructor();
        activityThreadConstructor.setAccessible(true);
        Object activityThread = activityThreadConstructor.newInstance();

        Field currentThread = activityThreadClass.getDeclaredField("sCurrentActivityThread");
        currentThread.setAccessible(true);
        currentThread.set(null, activityThread);
        Field systemThread = activityThreadClass.getDeclaredField("mSystemThread");
        systemThread.setAccessible(true);
        systemThread.setBoolean(activityThread, true);

        try {
            Class<?> internalClass = Class.forName("android.app.ActivityThreadInternal");
            Class<?> controllerClass = Class.forName("android.app.ConfigurationController");
            java.lang.reflect.Constructor<?> constructor = controllerClass.getDeclaredConstructor(internalClass);
            constructor.setAccessible(true);
            Object controller = constructor.newInstance(activityThread);
            Field field = activityThreadClass.getDeclaredField("mConfigurationController");
            field.setAccessible(true);
            field.set(activityThread, controller);
        } catch (Throwable ignored) {
            // Older Android versions do not have ConfigurationController.
        }

        try {
            Class<?> bindingClass = Class.forName("android.app.ActivityThread$AppBindData");
            java.lang.reflect.Constructor<?> constructor = bindingClass.getDeclaredConstructor();
            constructor.setAccessible(true);
            Object binding = constructor.newInstance();
            Object appInfo = Class.forName("android.content.pm.ApplicationInfo").getConstructor().newInstance();
            Field packageName = appInfo.getClass().getField("packageName");
            packageName.set(appInfo, "com.android.shell");
            Field appInfoField = bindingClass.getDeclaredField("appInfo");
            appInfoField.setAccessible(true);
            appInfoField.set(binding, appInfo);
            Field boundApplication = activityThreadClass.getDeclaredField("mBoundApplication");
            boundApplication.setAccessible(true);
            boundApplication.set(activityThread, binding);
        } catch (Throwable error) {
            System.err.println(TAG + ": could not set shell application identity: " + error);
        }

        return activityThread;
    }

    private static synchronized Object getShellContext() throws Exception {
        if (shellContext != null) {
            return shellContext;
        }
        Object activityThread = prepareShellRuntime();
        Class<?> contextClass = Class.forName("android.content.Context");
        Object context = Class.forName("android.app.ActivityThread").getMethod("getSystemContext")
                .invoke(activityThread);
        try {
            context = contextClass.getMethod("createPackageContext", String.class, int.class)
                    .invoke(context, "com.android.shell", 0);
        } catch (Throwable ignored) {
            // The system context still runs with shell UID; some OEMs block package-context lookup.
        }
        normalizeShellAttribution(context);
        shellContext = context;
        return shellContext;
    }

    private static void setIntegerIfAvailable(Class<?> formatClass, Object format, String key, int value) {
        try {
            formatClass.getMethod("setInteger", String.class, int.class).invoke(format, key, value);
        } catch (Throwable ignored) {
            // Optional encoder hints vary by Android release and codec.
        }
    }

    private static void setLongIfAvailable(Class<?> formatClass, Object format, String key, long value) {
        try {
            formatClass.getMethod("setLong", String.class, long.class).invoke(format, key, value);
        } catch (Throwable ignored) {
            // Optional encoder hints vary by Android release and codec.
        }
    }

    private static void setFloatIfAvailable(Class<?> formatClass, Object format, String key, float value) {
        try {
            formatClass.getMethod("setFloat", String.class, float.class).invoke(format, key, value);
        } catch (Throwable ignored) {
            // Optional encoder hints vary by Android release and codec.
        }
    }

    private static int sdkInt() {
        try {
            return Class.forName("android.os.Build$VERSION").getField("SDK_INT").getInt(null);
        } catch (Throwable ignored) {
            return 21;
        }
    }

    private static void drain(Class<?> codecClass, Object codec, FileOutputStream output) throws Exception {
        Class<?> bufferInfoClass = Class.forName("android.media.MediaCodec$BufferInfo");
        Object bufferInfo = bufferInfoClass.getConstructor().newInstance();
        Method dequeue = codecClass.getMethod("dequeueOutputBuffer", bufferInfoClass, long.class);
        Method getOutputBuffer = codecClass.getMethod("getOutputBuffer", int.class);
        Method releaseOutputBuffer = codecClass.getMethod("releaseOutputBuffer", int.class, boolean.class);
        Field offsetField = bufferInfoClass.getField("offset");
        Field sizeField = bufferInfoClass.getField("size");
        Field flagsField = bufferInfoClass.getField("flags");
        Field ptsField = bufferInfoClass.getField("presentationTimeUs");
        boolean firstVideoBufferLogged = false;
        int encodedFrameCount = 0;
        byte[] codecConfig = new byte[0];

        while (!Thread.currentThread().isInterrupted()) {
            int index = (Integer) dequeue.invoke(codec, bufferInfo, 100000L);
            if (index == INFO_TRY_AGAIN_LATER || index == INFO_OUTPUT_BUFFERS_CHANGED) {
                continue;
            }
            if (index == INFO_OUTPUT_FORMAT_CHANGED) {
                Object format = codecClass.getMethod("getOutputFormat").invoke(codec);
                codecConfig = readCodecConfig(format);
                System.err.println(TAG + ": encoder output format: " + format);
                if (codecConfig.length > 0) {
                    System.err.println(TAG + ": cached AVC parameter sets, bytes=" + codecConfig.length);
                }
                System.err.flush();
                continue;
            }
            if (index < 0) {
                continue;
            }

            try {
                int size = sizeField.getInt(bufferInfo);
                int offset = offsetField.getInt(bufferInfo);
                int flags = flagsField.getInt(bufferInfo);
                ByteBuffer buffer = (ByteBuffer) getOutputBuffer.invoke(codec, index);
                if (buffer != null && size > 0 && (flags & FLAG_CODEC_CONFIG) == 0) {
                    if (!firstVideoBufferLogged) {
                        byte[] prefix = new byte[Math.min(size, 24)];
                        buffer.position(offset);
                        buffer.get(prefix);
                        System.err.println(TAG + ": encoder emitted first video buffer, bytes=" + size
                                + ", flags=" + flags + ", prefix=" + hexPrefix(prefix));
                        System.err.flush();
                        firstVideoBufferLogged = true;
                    }
                    buffer.position(offset);
                    buffer.limit(offset + size);
                    byte[] bytes = new byte[size];
                    buffer.get(bytes);
                    if ((flags & FLAG_KEY_FRAME) != 0 && codecConfig.length > 0) {
                        bytes = concatenate(codecConfig, bytes);
                    }
                    ByteBuffer packetHeader = ByteBuffer.allocate(16);
                    packetHeader.putInt(bytes.length);
                    long presentationTimeUs = ptsField.getLong(bufferInfo);
                    packetHeader.putLong(presentationTimeUs);
                    packetHeader.putInt(flags);
                    synchronized (output) {
                        output.write(packetHeader.array());
                        output.write(bytes);
                        output.flush();
                    }
                    if (encodedFrameCount++ < 3) {
                        System.err.println(TAG + ": wrote frame record size=" + size + ", ptsUs="
                                + presentationTimeUs + ", flags=" + flags);
                        System.err.flush();
                    }
                }
            } finally {
                releaseOutputBuffer.invoke(codec, index, false);
            }
        }
    }

    private static byte[] readCodecConfig(Object format) {
        try {
            Method getByteBuffer = format.getClass().getMethod("getByteBuffer", String.class);
            byte[] sps = asAnnexB(copyRemaining((ByteBuffer) getByteBuffer.invoke(format, "csd-0")));
            byte[] pps = asAnnexB(copyRemaining((ByteBuffer) getByteBuffer.invoke(format, "csd-1")));
            return concatenate(sps, pps);
        } catch (Throwable error) {
            System.err.println(TAG + ": AVC parameter sets unavailable: " + error);
            return new byte[0];
        }
    }

    private static byte[] copyRemaining(ByteBuffer buffer) {
        if (buffer == null) {
            return new byte[0];
        }
        ByteBuffer copy = buffer.duplicate();
        byte[] bytes = new byte[copy.remaining()];
        copy.get(bytes);
        return bytes;
    }

    private static byte[] asAnnexB(byte[] data) {
        if (data.length == 0 || hasAnnexBStartCode(data)) {
            return data;
        }
        return concatenate(ANNEX_B_START_CODE, data);
    }

    private static boolean hasAnnexBStartCode(byte[] data) {
        return data.length >= 3 && data[0] == 0 && data[1] == 0
                && (data[2] == 1 || (data.length >= 4 && data[2] == 0 && data[3] == 1));
    }

    private static byte[] concatenate(byte[] first, byte[] second) {
        byte[] result = new byte[first.length + second.length];
        System.arraycopy(first, 0, result, 0, first.length);
        System.arraycopy(second, 0, result, first.length, second.length);
        return result;
    }

    private static String hexPrefix(byte[] bytes) {
        StringBuilder value = new StringBuilder();
        for (int i = 0; i < bytes.length; i++) {
            if (i > 0) {
                value.append(' ');
            }
            value.append(String.format("%02x", bytes[i] & 0xff));
        }
        return value.toString();
    }

}
