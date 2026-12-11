import com.romraider.maps.DataCell;
import com.romraider.maps.Rom;
import com.romraider.maps.Table;
import com.romraider.maps.Table3D;
import com.romraider.swing.JProgressPane;
import com.romraider.util.SettingsManager;
import com.romraider.xml.DOMRomUnmarshaller;
import java.io.File;
import java.nio.ByteBuffer;
import java.nio.ByteOrder;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.Arrays;
import javax.xml.parsers.DocumentBuilderFactory;
import org.w3c.dom.Document;
import org.w3c.dom.Node;

// Independent offline compatibility probe. The input fixture uses invented
// values and the generated workspace is not an ECU ROM. No hardware APIs run.
public class RomRaiderConverterProbe {
    private static void require(boolean ok, String message) {
        if (!ok) throw new AssertionError(message);
    }
    private static void equal(double got, double want, String label) {
        require(Math.abs(got-want)<0.00001, label+": got "+got+" expected "+want);
    }
    private static Table map(Rom rom, String id) {
        for (Table t: rom.getTables()) {
            if (t.getName().endsWith("["+id+"]")) return t;
        }
        throw new AssertionError("Missing editable map "+id);
    }
    private static int verifyDecoded(Table table, byte[] original) {
        ByteBuffer backing = ByteBuffer.wrap(original).order(ByteOrder.BIG_ENDIAN);
        int count = 0;
        if(table instanceof Table3D) {
            Table3D t = (Table3D)table;
            for(int r=0;r<t.getSizeY();r++) for(int c=0;c<t.getSizeX();c++) {
                float wanted = backing.getFloat(t.getStorageAddress()+4*(r*t.getSizeX()+c));
                require(Float.floatToIntBits((float)t.get3dData()[c][r].getRealValue())==Float.floatToIntBits(wanted), "3D cell decode mismatch in "+t.getName());
                count++;
            }
            count += verifyDecoded(t.getXAxis(), original);
            count += verifyDecoded(t.getYAxis(), original);
        } else {
            for(int i=0;i<table.getData().length;i++) {
                float wanted = backing.getFloat(table.getStorageAddress()+4*i);
                require(Float.floatToIntBits((float)table.getDataCell(i).getRealValue())==Float.floatToIntBits(wanted), "Cell decode mismatch in "+table.getName());
                count++;
            }
        }
        return count;
    }
    public static void main(String[] args) throws Exception {
        System.setProperty("java.awt.headless", "true");
        SettingsManager.setTesting(true);
        SettingsManager.getSettings().setUserLevel(5);
        File definition = Path.of(args[0]).toFile();
        byte[] original = Files.readAllBytes(Path.of(args[1]));
        byte[] modelBytes = original.clone();
        DocumentBuilderFactory factory = DocumentBuilderFactory.newInstance();
        factory.setFeature("http://apache.org/xml/features/disallow-doctype-decl", true);
        Document doc = factory.newDocumentBuilder().parse(definition);
        DOMRomUnmarshaller loader = new DOMRomUnmarshaller();
        Node match = loader.checkDefinitionMatch(doc.getDocumentElement(), modelBytes);
        require(match != null, "RomRaider did not match the synthetic file identity");
        JProgressPane progress = new JProgressPane();
        Rom rom = loader.unmarshallXMLDefinition(definition, doc.getDocumentElement(), match, modelBytes, progress);
        int expected = args.length > 3 ? Integer.parseInt(args[3]) : 10;
        require(rom.getTables().size()==expected, "Unexpected editable table count before population");
        rom.populateTables(modelBytes, progress);
        require(rom.getFaultyTables().isEmpty(), "Faulty tables: "+rom.getFaultyTables());
        require(rom.getTables().size()==expected, "RomRaider dropped a table");
        require(rom.getRomIDString().startsWith("GC8TUNE_NONFLASH_"), "Wrong model identity");
        require(rom.getRomID().getRamOffset()==0, "File length incorrectly created a RAM offset");
        require(Arrays.equals(rom.saveFile(), original), "Unedited RomRaider model changed workspace bytes");
        int decoded = 0;
        for(Table table: rom.getTables()) decoded += verifyDecoded(table, original);
        if(args.length > 3) {
            System.out.println("PASS: "+expected+"/"+expected+" actual-source editable tables loaded without a faulty table");
            System.out.println("PASS: "+decoded+" engineering-value cells and axis cells match big-endian backing bytes");
            System.out.println("PASS: no-edit Rom.saveFile is byte-identical; no calibration values printed or edited");
            return;
        }
        equal(map(rom, "maf_bias").getDataCell(0).getRealValue(), 11.25, "scalar");
        require(map(rom, "base_spark_rpm_index").getData().length==16, "2D axis-map vector lost elements");
        equal(map(rom, "base_spark_rpm_index").getDataCell(1).getRealValue(), 1217, "vector");
        Table3D spark = (Table3D) map(rom, "base_spark_mt");
        Table3D learned = (Table3D) map(rom, "learned_spark_mt");
        require(spark.getSizeX()==16 && spark.getSizeY()==16, "3D dimensions");
        equal(spark.get3dData()[3][2].getRealValue(), 2.28, "row-major value (row 2, col 3)");
        equal(spark.getXAxis().getDataCell(3).getRealValue(), 0.62, "3D X/load axis");
        equal(spark.getYAxis().getDataCell(2).getRealValue(), 1517, "3D Y/rpm axis");
        require(spark.getXAxis().getStorageAddress()==learned.getXAxis().getStorageAddress(), "Shared X span");
        require(spark.getYAxis().getStorageAddress()==learned.getYAxis().getStorageAddress(), "Shared Y span");
        equal(map(rom, "wideband_enable").getDataCell(0).getRealValue(), 0, "flag");
        Table scalar = map(rom, "maf_bias");
        scalar.getDataCell(0).setRealValue("12.345");
        byte[] edited = rom.saveFile();
        int offset = scalar.getStorageAddress();
        float backed = ByteBuffer.wrap(edited, offset, 4).order(ByteOrder.BIG_ENDIAN).getFloat();
        equal(backed, 12.345, "RomRaider saved big-endian float");
        int changed = 0;
        for(int i=0;i<edited.length;i++) {
            if(edited[i]!=original[i]) {
                require(i>=offset && i<offset+4, "Unexpected save changed offset "+i);
                changed++;
            }
        }
        require(changed>0, "RomRaider save did not edit binary");
        Files.write(Path.of(args[2]), edited);
        System.out.println("PASS: official RomRaider release loader matched unique workspace identity");
        System.out.println("PASS: populated 10/10 editable maps with no faulty or dropped tables");
        System.out.println("PASS: no-edit save is byte-identical; scalar, flag, vector, 3D values and dimensions decode correctly");
        System.out.println("PASS: row-major orientation and shared RPM/load axis addresses are correct");
        System.out.println("PASS: real DataCell edit + Rom.saveFile changed only the intended float32 cell at "+offset);
        System.out.println("Edited file: "+args[2]);
    }
}
