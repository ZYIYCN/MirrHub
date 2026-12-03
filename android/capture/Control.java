package com.mirrhub.capture;

import java.io.DataInputStream;
import java.io.EOFException;
import java.io.FileOutputStream;
import java.lang.reflect.Array;
import java.lang.reflect.Constructor;
import java.lang.reflect.Field;
import java.lang.reflect.Method;
import java.nio.ByteBuffer;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

/** Reads validated MirrHub control messages and injects them as shell. */
final class Control implements Runnable {
    private static final String TAG = "MirrHubControl";

    private static final int TYPE_TOUCH = 1;
    private static final int TYPE_SCROLL = 2;
    private static final int TYPE_KEY = 3;
    private static final int TYPE_TEXT = 4;
    private static final int TYPE_COMMAND = 5;
    private static final int TYPE_SET_CLIPBOARD = 6;
    private static final int TYPE_GET_CLIPBOARD = 7;
    private static final int TYPE_START_APP = 8;

    private static final int RESPONSE_FLAG = 0x80000000;
    private static final int RESPONSE_CLIPBOARD = 1;
    private static final int RESPONSE_ERROR = 2;

    private static final int ACTION_DOWN = 0;
    private static final int ACTION_UP = 1;
    private static final int ACTION_MOVE = 2;
    private static final int ACTION_CANCEL = 3;
    private static final int ACTION_POINTER_DOWN = 5;
    private static final int ACTION_POINTER_UP = 6;
    private static final int ACTION_SCROLL = 8;
    private static final int POINTER_INDEX_SHIFT = 8;

    private static final int SOURCE_KEYBOARD = 0x101;
    private static final int SOURCE_TOUCHSCREEN = 0x1002;
    private static final int SOURCE_MOUSE = 0x2002;
    private static final int TOOL_TYPE_FINGER = 1;
    private static final int VIRTUAL_KEYBOARD = -1;
    private static final int AXIS_VSCROLL = 9;
    private static final int AXIS_HSCROLL = 10;

    private final DataInputStream input = new DataInputStream(System.in);
    private final FileOutputStream output;
    private final Object context;
    private final int width;
    private final int height;
    private final Map<Long, TouchPoint> pointers = new LinkedHashMap<Long, TouchPoint>();

    private Object inputManager;
    private Method injectInputEvent;
    private long touchDownTime;
    private int nextAndroidPointerId;
    private Thread captureThread;

    Control(Object context, int width, int height, FileOutputStream output) {
        this.context = context;
        this.width = width;
        this.height = height;
        this.output = output;
    }

    void start(Thread thread) {
        captureThread = thread;
        Thread controlThread = new Thread(this, "mirrhub-control");
        controlThread.setDaemon(true);
        controlThread.start();
    }

    @Override
    public void run() {
        try {
            prepareInputManager();
            System.err.println(TAG + ": control channel ready");
            System.err.flush();
            while (true) {
                int type = input.readUnsignedByte();
                try {
                    dispatch(type);
                } catch (Throwable error) {
                    reportError(error);
                }
            }
        } catch (EOFException ignored) {
            // Closing the ADB stdin terminates the capture process.
        } catch (Throwable error) {
            System.err.println(TAG + ": control channel failed: " + error);
            error.printStackTrace(System.err);
            System.err.flush();
        } finally {
            if (captureThread != null) {
                captureThread.interrupt();
            }
        }
    }

    private void dispatch(int type) throws Exception {
        switch (type) {
            case TYPE_TOUCH:
                injectTouch(input.readUnsignedByte(), input.readLong(), input.readFloat(), input.readFloat(), input.readFloat());
                return;
            case TYPE_SCROLL:
                injectScroll(input.readFloat(), input.readFloat(), input.readFloat(), input.readFloat());
                return;
            case TYPE_KEY:
                injectKey(input.readUnsignedByte(), input.readInt(), input.readInt(), input.readInt());
                return;
            case TYPE_TEXT:
                injectText(readText(16 << 10));
                return;
            case TYPE_COMMAND:
                runCommand(input.readUnsignedByte());
                return;
            case TYPE_SET_CLIPBOARD:
                setClipboard(readText(32 << 10), input.readUnsignedByte() != 0);
                return;
            case TYPE_GET_CLIPBOARD:
                getClipboard(input.readUnsignedByte());
                return;
            case TYPE_START_APP:
                startApp(readText(512));
                return;
            default:
                throw new IllegalArgumentException("unknown control type " + type);
        }
    }

    private String readText(int maxBytes) throws Exception {
        int size = input.readInt();
        if (size < 0 || size > maxBytes) {
            throw new IllegalArgumentException("invalid control text size " + size);
        }
        byte[] bytes = new byte[size];
        input.readFully(bytes);
        return new String(bytes, StandardCharsets.UTF_8);
    }

    private void prepareInputManager() throws Exception {
        inputManager = context.getClass().getMethod("getSystemService", String.class).invoke(context, "input");
        if (inputManager == null) {
            Class<?> managerClass = Class.forName("android.hardware.input.InputManager");
            inputManager = managerClass.getMethod("getInstance").invoke(null);
        }
        injectInputEvent = inputManager.getClass().getMethod("injectInputEvent",
                Class.forName("android.view.InputEvent"), int.class);
    }

    private boolean inject(Object event) throws Exception {
        return inject(event, 0);
    }

    private boolean inject(Object event, int mode) throws Exception {
        return (Boolean) injectInputEvent.invoke(inputManager, event, mode);
    }

    private long uptimeMillis() throws Exception {
        return (Long) Class.forName("android.os.SystemClock").getMethod("uptimeMillis").invoke(null);
    }

    private void injectKey(int action, int keycode, int repeat, int metaState) throws Exception {
        injectKey(action, keycode, repeat, metaState, 0);
    }

    private void injectKey(int action, int keycode, int repeat, int metaState, int mode) throws Exception {
        long now = uptimeMillis();
        Class<?> keyEventClass = Class.forName("android.view.KeyEvent");
        Constructor<?> constructor = keyEventClass.getConstructor(long.class, long.class, int.class, int.class,
                int.class, int.class, int.class, int.class, int.class, int.class);
        Object event = constructor.newInstance(now, now, action, keycode, repeat, metaState,
                VIRTUAL_KEYBOARD, 0, 0, SOURCE_KEYBOARD);
        if (!inject(event, mode)) {
            throw new IllegalStateException("Android rejected key event " + keycode);
        }
    }

    private void pressKey(int keycode) throws Exception {
        injectKey(ACTION_DOWN, keycode, 0, 0);
        injectKey(ACTION_UP, keycode, 0, 0);
    }

    private void pressKeyAndWait(int keycode) throws Exception {
        injectKey(ACTION_DOWN, keycode, 0, 0, 2);
        injectKey(ACTION_UP, keycode, 0, 0, 2);
    }

    private void injectText(String text) throws Exception {
        Class<?> keyMapClass = Class.forName("android.view.KeyCharacterMap");
        Object keyMap = keyMapClass.getMethod("load", int.class).invoke(null, VIRTUAL_KEYBOARD);
        Object events = keyMapClass.getMethod("getEvents", char[].class).invoke(keyMap, (Object) text.toCharArray());
        if (events == null) {
            throw new IllegalArgumentException("text contains characters unavailable on the Android key map; use clipboard paste");
        }
        int count = Array.getLength(events);
        for (int i = 0; i < count; i++) {
            if (!inject(Array.get(events, i))) {
                throw new IllegalStateException("Android rejected text event");
            }
        }
    }

    private void injectTouch(int action, long pointerId, float normalizedX, float normalizedY, float pressure) throws Exception {
        TouchPoint point = pointers.get(pointerId);
        if (action == ACTION_DOWN) {
            if (point != null || pointers.size() >= 10) {
                throw new IllegalArgumentException("invalid pointer down " + pointerId);
            }
            point = new TouchPoint(nextPointerId(), normalizedX * width, normalizedY * height, pressure);
            pointers.put(pointerId, point);
            if (pointers.size() == 1) {
                touchDownTime = uptimeMillis();
            }
        } else if (point == null) {
            throw new IllegalArgumentException("unknown pointer " + pointerId);
        } else {
            point.x = normalizedX * width;
            point.y = normalizedY * height;
            point.pressure = pressure;
        }

        List<TouchPoint> snapshot = new ArrayList<TouchPoint>(pointers.values());
        int pointerIndex = snapshot.indexOf(point);
        int androidAction = action;
        if (action == ACTION_DOWN && snapshot.size() > 1) {
            androidAction = ACTION_POINTER_DOWN | (pointerIndex << POINTER_INDEX_SHIFT);
        } else if (action == ACTION_UP && snapshot.size() > 1) {
            androidAction = ACTION_POINTER_UP | (pointerIndex << POINTER_INDEX_SHIFT);
        }

        Object event = obtainMotionEvent(androidAction, snapshot, SOURCE_TOUCHSCREEN, 0, 0, 0);
        if (!inject(event)) {
            throw new IllegalStateException("Android rejected touch event");
        }
        recycle(event);

        if (action == ACTION_UP) {
            pointers.remove(pointerId);
        } else if (action == ACTION_CANCEL) {
            pointers.clear();
        }
    }

    private int nextPointerId() {
        for (int attempt = 0; attempt < 32; attempt++) {
            int candidate = nextAndroidPointerId++ & 31;
            boolean used = false;
            for (TouchPoint point : pointers.values()) {
                used |= point.id == candidate;
            }
            if (!used) {
                return candidate;
            }
        }
        return 0;
    }

    private void injectScroll(float normalizedX, float normalizedY, float hScroll, float vScroll) throws Exception {
        List<TouchPoint> points = new ArrayList<TouchPoint>();
        points.add(new TouchPoint(0, normalizedX * width, normalizedY * height, 0));
        Object event = obtainMotionEvent(ACTION_SCROLL, points, SOURCE_MOUSE, hScroll, vScroll, 0);
        if (!inject(event)) {
            throw new IllegalStateException("Android rejected scroll event");
        }
        recycle(event);
    }

    private Object obtainMotionEvent(int action, List<TouchPoint> points, int source,
            float hScroll, float vScroll, int buttons) throws Exception {
        Class<?> motionClass = Class.forName("android.view.MotionEvent");
        Class<?> propertiesClass = Class.forName("android.view.MotionEvent$PointerProperties");
        Class<?> coordsClass = Class.forName("android.view.MotionEvent$PointerCoords");
        Object properties = Array.newInstance(propertiesClass, points.size());
        Object coords = Array.newInstance(coordsClass, points.size());
        for (int i = 0; i < points.size(); i++) {
            TouchPoint point = points.get(i);
            Object property = propertiesClass.getConstructor().newInstance();
            propertiesClass.getField("id").setInt(property, point.id);
            propertiesClass.getField("toolType").setInt(property, source == SOURCE_MOUSE ? 3 : TOOL_TYPE_FINGER);
            Array.set(properties, i, property);

            Object coordinate = coordsClass.getConstructor().newInstance();
            coordsClass.getField("x").setFloat(coordinate, point.x);
            coordsClass.getField("y").setFloat(coordinate, point.y);
            coordsClass.getField("pressure").setFloat(coordinate, point.pressure);
            coordsClass.getField("size").setFloat(coordinate, 1f);
            if (source == SOURCE_MOUSE) {
                Method setAxis = coordsClass.getMethod("setAxisValue", int.class, float.class);
                setAxis.invoke(coordinate, AXIS_HSCROLL, hScroll);
                setAxis.invoke(coordinate, AXIS_VSCROLL, vScroll);
            }
            Array.set(coords, i, coordinate);
        }
        long now = uptimeMillis();
        long down = touchDownTime == 0 ? now : touchDownTime;
        Method obtain = motionClass.getMethod("obtain", long.class, long.class, int.class, int.class,
                properties.getClass(), coords.getClass(), int.class, int.class, float.class, float.class,
                int.class, int.class, int.class, int.class);
        return obtain.invoke(null, down, now, action, points.size(), properties, coords, 0, buttons,
                1f, 1f, 0, 0, source, 0);
    }

    private void recycle(Object event) {
        try {
            event.getClass().getMethod("recycle").invoke(event);
        } catch (Throwable ignored) {
            // Recycling is only an allocation optimization.
        }
    }

    private void runCommand(int command) throws Exception {
        switch (command) {
            case 1:
                statusBar("expandNotificationsPanel");
                return;
            case 2:
                statusBar("expandSettingsPanel");
                return;
            case 3:
                statusBar("collapsePanels");
                return;
            case 4:
                pressKey(224); // KEYCODE_WAKEUP
                return;
            case 5:
                pressKey(223); // KEYCODE_SLEEP
                return;
            case 6:
                rotateDevice();
                return;
            case 7:
                new ProcessBuilder("am", "start", "-a", "android.settings.HARD_KEYBOARD_SETTINGS").start();
                return;
            case 8:
                try {
                    Main.requestKeyFrame();
                } catch (Throwable error) {
                    System.err.println(TAG + ": keyframe request unavailable: " + error);
                    System.err.flush();
                }
                return;
            default:
                throw new IllegalArgumentException("unknown device command " + command);
        }
    }

    private Object service(String name, String interfaceName) throws Exception {
        Class<?> serviceManager = Class.forName("android.os.ServiceManager");
        Object binder = serviceManager.getMethod("getService", String.class).invoke(null, name);
        Class<?> stub = Class.forName(interfaceName + "$Stub");
        return stub.getMethod("asInterface", Class.forName("android.os.IBinder")).invoke(null, binder);
    }

    private void statusBar(String operation) throws Exception {
        Object manager = service("statusbar", "com.android.internal.statusbar.IStatusBarService");
        if ("expandSettingsPanel".equals(operation)) {
            try {
                manager.getClass().getMethod(operation, String.class).invoke(manager, (Object) null);
            } catch (NoSuchMethodException oldVersion) {
                manager.getClass().getMethod(operation).invoke(manager);
            }
        } else {
            manager.getClass().getMethod(operation).invoke(manager);
        }
    }

    private void rotateDevice() throws Exception {
        Object manager = service("window", "android.view.IWindowManager");
        Method rotationMethod;
        try {
            rotationMethod = manager.getClass().getMethod("getDefaultDisplayRotation");
        } catch (NoSuchMethodException oldVersion) {
            rotationMethod = manager.getClass().getMethod("getRotation");
        }
        int current = (Integer) rotationMethod.invoke(manager);
        int rotation = (current & 1) ^ 1;
        try {
            manager.getClass().getMethod("freezeDisplayRotation", int.class, int.class, String.class)
                    .invoke(manager, 0, rotation, "MirrHub#rotate");
        } catch (NoSuchMethodException versionOne) {
            try {
                manager.getClass().getMethod("freezeDisplayRotation", int.class, int.class)
                        .invoke(manager, 0, rotation);
            } catch (NoSuchMethodException legacy) {
                manager.getClass().getMethod("freezeRotation", int.class).invoke(manager, rotation);
            }
        }
    }

    private Object clipboardManager() throws Exception {
        Object manager = context.getClass().getMethod("getSystemService", String.class).invoke(context, "clipboard");
        if (manager == null) {
            throw new IllegalStateException("clipboard service unavailable");
        }
        Class<?> current = manager.getClass();
        while (current != null) {
            try {
                Field contextField = current.getDeclaredField("mContext");
                contextField.setAccessible(true);
                contextField.set(manager, context);
                break;
            } catch (NoSuchFieldException ignored) {
                current = current.getSuperclass();
            }
        }
        return manager;
    }

    private void setClipboard(String text, boolean paste) throws Exception {
        Object manager = clipboardManager();
        Class<?> clipDataClass = Class.forName("android.content.ClipData");
        Object clip = clipDataClass.getMethod("newPlainText", CharSequence.class, CharSequence.class)
                .invoke(null, null, text);
        manager.getClass().getMethod("setPrimaryClip", clipDataClass).invoke(manager, clip);
        if (paste) {
            pressKey(279); // KEYCODE_PASTE
        }
    }

    private void getClipboard(int copyKey) throws Exception {
        if (copyKey == 1) {
            pressKeyAndWait(278); // KEYCODE_COPY
        } else if (copyKey == 2) {
            pressKeyAndWait(277); // KEYCODE_CUT
        }
        Object manager = clipboardManager();
        Object clip = manager.getClass().getMethod("getPrimaryClip").invoke(manager);
        String text = "";
        if (clip != null) {
            int count = (Integer) clip.getClass().getMethod("getItemCount").invoke(clip);
            if (count > 0) {
                Object item = clip.getClass().getMethod("getItemAt", int.class).invoke(clip, 0);
                Object value = item.getClass().getMethod("getText").invoke(item);
                if (value != null) {
                    text = value.toString();
                }
            }
        }
        sendResponse(RESPONSE_CLIPBOARD, text);
    }

    private void startApp(String packageName) throws Exception {
        new ProcessBuilder("monkey", "-p", packageName, "-c", "android.intent.category.LAUNCHER", "1").start();
    }

    private void reportError(Throwable error) {
        Throwable cause = error.getCause() == null ? error : error.getCause();
        String message = cause.getClass().getSimpleName() + ": " + String.valueOf(cause.getMessage());
        System.err.println(TAG + ": " + message);
        System.err.flush();
        try {
            sendResponse(RESPONSE_ERROR, message);
        } catch (Exception ignored) {
            // The video pipe may already be closed.
        }
    }

    private void sendResponse(int type, String value) throws Exception {
        byte[] data = value.getBytes(StandardCharsets.UTF_8);
        ByteBuffer header = ByteBuffer.allocate(16);
        header.putInt(data.length);
        header.putLong(0);
        header.putInt(RESPONSE_FLAG | type);
        synchronized (output) {
            output.write(header.array());
            output.write(data);
            output.flush();
        }
    }

    private static final class TouchPoint {
        final int id;
        float x;
        float y;
        float pressure;

        TouchPoint(int id, float x, float y, float pressure) {
            this.id = id;
            this.x = x;
            this.y = y;
            this.pressure = pressure;
        }
    }
}
