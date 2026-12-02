package com.mirrhub.capture;

import java.io.FileOutputStream;
import java.lang.reflect.Method;
import java.lang.reflect.Proxy;
import java.nio.ByteBuffer;
import java.nio.ByteOrder;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.atomic.AtomicBoolean;

/** Reports default-display geometry changes through the capture stream. */
final class DisplayWatcher {
    private static final int RESPONSE_FLAG = 0x80000000;
    private static final int RESPONSE_DISPLAY_CHANGED = 3;

    private final Object context;
    private final FileOutputStream output;
    private final int expectedWidth;
    private final int expectedHeight;
    private final AtomicBoolean reported = new AtomicBoolean();

    private int initialWidth;
    private int initialHeight;
    private int initialRotation = -1;

    private Object manager;
    private Object listener;
    private Object handlerThread;
    private Method unregisterMethod;

    DisplayWatcher(Object context, FileOutputStream output, int expectedWidth, int expectedHeight) {
        this.context = context;
        this.output = output;
        this.expectedWidth = expectedWidth;
        this.expectedHeight = expectedHeight;
    }

    void start() throws Exception {
        Class<?> contextClass = Class.forName("android.content.Context");
        manager = contextClass.getMethod("getSystemService", String.class).invoke(context, "display");
        if (manager == null) {
            throw new IllegalStateException("DisplayManager is unavailable");
        }
        int[] geometry = readGeometry();
        initialWidth = geometry[0];
        initialHeight = geometry[1];
        initialRotation = geometry[2];

        // A persisted geometry may describe the previous orientation. Report the
        // mismatch before encoding frames so the host can refresh and persist it.
        if (initialWidth != expectedWidth || initialHeight != expectedHeight) {
            reported.set(true);
            sendDisplayChanged();
        }

        Class<?> listenerClass = Class.forName("android.hardware.display.DisplayManager$DisplayListener");
        Class<?> handlerThreadClass = Class.forName("android.os.HandlerThread");
        handlerThread = handlerThreadClass.getConstructor(String.class).newInstance("MirrHubDisplayWatcher");
        handlerThreadClass.getMethod("start").invoke(handlerThread);
        Object looper = handlerThreadClass.getMethod("getLooper").invoke(handlerThread);
        Class<?> looperClass = Class.forName("android.os.Looper");
        Class<?> handlerClass = Class.forName("android.os.Handler");
        Object handler = handlerClass.getConstructor(looperClass).newInstance(looper);

        listener = Proxy.newProxyInstance(listenerClass.getClassLoader(), new Class<?>[] {listenerClass},
                (proxy, method, args) -> {
                    if (method.getDeclaringClass() == Object.class) {
                        if ("toString".equals(method.getName())) {
                            return "MirrHubDisplayListener";
                        }
                        if ("hashCode".equals(method.getName())) {
                            return Integer.valueOf(System.identityHashCode(proxy));
                        }
                        if ("equals".equals(method.getName())) {
                            return Boolean.valueOf(proxy == args[0]);
                        }
                    }
                    if ("onDisplayChanged".equals(method.getName()) && args != null
                            && ((Integer) args[0]).intValue() == 0) {
                        onDefaultDisplayChanged();
                    }
                    return null;
                });
        Method registerMethod = manager.getClass().getMethod("registerDisplayListener", listenerClass, handlerClass);
        unregisterMethod = manager.getClass().getMethod("unregisterDisplayListener", listenerClass);
        registerMethod.invoke(manager, listener, handler);
    }

    void close() {
        if (manager != null && listener != null && unregisterMethod != null) {
            try {
                unregisterMethod.invoke(manager, listener);
            } catch (Throwable ignored) {
                // Capture teardown continues even if this vendor cannot unregister cleanly.
            }
        }
        if (handlerThread != null) {
            try {
                handlerThread.getClass().getMethod("quitSafely").invoke(handlerThread);
            } catch (Throwable ignored) {
                // HandlerThread cleanup is best-effort on vendor Android builds.
            }
        }
    }

    private void onDefaultDisplayChanged() {
        try {
            int[] geometry = readGeometry();
            int width = geometry[0];
            int height = geometry[1];
            int rotation = geometry[2];
            boolean changed = width != initialWidth || height != initialHeight;
            if (!changed) {
                // A few devices keep a fixed display size while reporting rotation separately.
                changed = rotation != initialRotation;
            }
            if (changed && reported.compareAndSet(false, true)) {
                sendDisplayChanged();
            }
        } catch (Throwable ignored) {
            // A failed optional orientation notification must not stop video capture.
        }
    }

    private int[] readGeometry() throws Exception {
        Object display = manager.getClass().getMethod("getDisplay", int.class).invoke(manager, 0);
        if (display == null) {
            throw new IllegalStateException("Default display is unavailable");
        }
        Class<?> pointClass = Class.forName("android.graphics.Point");
        Object point = pointClass.getConstructor().newInstance();
        display.getClass().getMethod("getRealSize", pointClass).invoke(display, point);
        return new int[] {
                pointClass.getField("x").getInt(point),
                pointClass.getField("y").getInt(point),
                ((Integer) display.getClass().getMethod("getRotation").invoke(display)).intValue()
        };
    }

    private void sendDisplayChanged() throws Exception {
        byte[] data = "display-changed".getBytes(StandardCharsets.UTF_8);
        ByteBuffer header = ByteBuffer.allocate(16).order(ByteOrder.BIG_ENDIAN);
        header.putInt(data.length);
        header.putLong(0);
        header.putInt(RESPONSE_FLAG | RESPONSE_DISPLAY_CHANGED);
        synchronized (output) {
            output.write(header.array());
            output.write(data);
            output.flush();
        }
    }
}
